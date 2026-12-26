// Package picture takes an image as it comes, from a file or the clipboard, and
// leaves it as a model is given it: in a format it takes and within the limits.
package picture

import (
	"bytes"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The limits of one image. What passes them is shrunk, and what has more than
// MaxPixels is not even decoded.
const (
	MaxSide   = 2000
	MaxBytes  = 3 << 20
	MaxPixels = 50_000_000
)

const (
	typePNG  = "image/png"
	typeJPEG = "image/jpeg"
	typeGIF  = "image/gif"
	typeWebP = "image/webp"
	typeBMP  = "image/bmp" // it is never left like this: no model takes it
)

// format is how one kind of image is read. A nil decode is of one that the
// standard library cannot open, which goes as it is or not at all.
type format struct {
	kind   string
	size   func([]byte) (int, int, error)
	decode func([]byte) (image.Image, error)
}

// sniff tells the format by the content, whatever the name says.
func sniff(data []byte) (format, bool) {
	has := func(at int, mark string) bool {
		return len(data) >= at+len(mark) && string(data[at:at+len(mark)]) == mark
	}
	switch {
	case has(0, "\x89PNG\r\n\x1a\n"):
		return standard(typePNG, png.DecodeConfig, png.Decode), true
	case has(0, "\xff\xd8\xff"):
		return standard(typeJPEG, jpeg.DecodeConfig, jpeg.Decode), true
	case has(0, "GIF87a"), has(0, "GIF89a"):
		f := standard(typeGIF, gif.DecodeConfig, gif.Decode)
		f.decode = firstFrame
		return f, true
	case has(0, "RIFF") && has(8, "WEBP"):
		return format{kind: typeWebP, size: webpSize}, true
	case has(0, "BM") && isDIB(data[min(14, len(data)):]):
		return format{typeBMP, fileSize, fileDecode}, true
	case isDIB(data):
		return format{typeBMP, dibSize, dibDecode}, true
	}
	return format{}, false
}

// standard is a format of the standard library.
func standard(kind string, config func(io.Reader) (image.Config, error), decode func(io.Reader) (image.Image, error)) format {
	return format{
		kind: kind,
		size: func(data []byte) (int, int, error) {
			c, err := config(bytes.NewReader(data))
			return c.Width, c.Height, err
		},
		decode: func(data []byte) (image.Image, error) { return decode(bytes.NewReader(data)) },
	}
}

// firstFrame is the first frame of a GIF, on a canvas of the size of the whole.
func firstFrame(data []byte) (image.Image, error) {
	c, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	frame, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
	draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Src)
	return canvas, nil
}

// Fit is the image of the data within the limits, without a name. The error is
// a *words.Fault that says why it is rejected.
func Fit(data []byte) (chat.Image, error) {
	var none chat.Image
	f, ok := sniff(data)
	if !ok {
		return none, words.NewFault("picture.unknown")
	}
	w, h, err := f.size(data)
	if err != nil || w <= 0 || h <= 0 {
		return none, words.NewFault("picture.unreadable")
	}
	// divided, so that huge sides do not overflow
	if int64(w) > MaxPixels/int64(h) {
		return none, words.NewFault("picture.too_big", "width", w, "height", h, "max", MaxPixels/1_000_000)
	}
	within := w <= MaxSide && h <= MaxSide && len(data) <= MaxBytes
	as := chat.Image{Picture: chat.Picture{Width: w, Height: h}, Type: f.kind, Data: data}
	if f.decode == nil {
		if !within {
			return none, words.NewFault("picture.webp_big", "side", MaxSide, "max", MaxBytes>>20)
		}
		return as, nil
	}
	// decoded also when it goes as it is: a cut one is told here
	img, err := f.decode(data)
	if err != nil {
		return none, words.NewFault("picture.unreadable")
	}
	turn := 1
	if f.kind == typeJPEG {
		turn = orientation(data)
	}
	if turn >= 5 { // lying on its side
		w, h = h, w
		as.Width, as.Height = w, h
	}
	if within && f.kind != typeBMP {
		return as, nil
	}
	as, err = shrink(img, f.kind == typeJPEG, turn)
	if err != nil {
		return none, words.NewFault("picture.unreadable")
	}
	if as.Width != w || as.Height != h {
		as.WasWidth, as.WasHeight = w, h
	}
	return as, nil
}
