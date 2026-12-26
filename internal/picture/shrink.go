package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// shrink makes the image fit: it brings the long side within MaxSide and tries
// encodings until one is within MaxBytes, making it smaller if none is. A photo
// is not tried as PNG, which only makes it heavier. turn is the orientation the
// result is left without.
func shrink(src image.Image, photo bool, turn int) (chat.Image, error) {
	full := toRGBA(src)
	w, h := full.Rect.Dx(), full.Rect.Dy()
	long := max(w, h)
	for side := min(long, MaxSide); side > 0; side = side * 3 / 4 {
		scaled := func(n int) int { return max(1, (n*side+long/2)/long) }
		img := orient(average(full, scaled(w), scaled(h)), turn)
		as := chat.Image{Picture: chat.Picture{Width: img.Rect.Dx(), Height: img.Rect.Dy()}}
		var b bytes.Buffer
		if !photo {
			if err := png.Encode(&b, img); err != nil {
				return as, err
			}
			if b.Len() <= MaxBytes {
				as.Type, as.Data = typePNG, b.Bytes()
				return as, nil
			}
		}
		flat := onWhite(img)
		for _, quality := range []int{90, 80} {
			b.Reset()
			if err := jpeg.Encode(&b, flat, &jpeg.Options{Quality: quality}); err != nil {
				return as, err
			}
			if b.Len() <= MaxBytes {
				as.Type, as.Data = typeJPEG, b.Bytes()
				return as, nil
			}
		}
	}
	return chat.Image{}, errors.ErrUnsupported
}

// toRGBA is the image with its colors premultiplied and its corner at zero.
func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	if rgba, ok := src.(*image.RGBA); ok && b.Min == (image.Point{}) {
		return rgba
	}
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, src, b.Min, draw.Src)
	return out
}

// onWhite is the image without transparency, which JPEG does not have.
func onWhite(src *image.RGBA) *image.RGBA {
	if src.Opaque() {
		return src
	}
	out := image.NewRGBA(src.Rect)
	draw.Draw(out, out.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(out, out.Rect, src, image.Point{}, draw.Over)
	return out
}

// average shrinks to w by h: each pixel is the mean of the ones it covers.
func average(src *image.RGBA, w, h int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if w == sw && h == sh {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		top := y * sh / h
		bottom := max(top+1, (y+1)*sh/h)
		for x := range w {
			left := x * sw / w
			right := max(left+1, (x+1)*sw/w)
			var sum [4]int
			for sy := top; sy < bottom; sy++ {
				row := src.Pix[src.PixOffset(left, sy):src.PixOffset(right, sy)]
				for i, v := range row {
					sum[i%4] += int(v)
				}
			}
			n := (bottom - top) * (right - left)
			at := out.PixOffset(x, y)
			for i, v := range sum {
				out.Pix[at+i] = uint8((v + n/2) / n)
			}
		}
	}
	return out
}

// orient turns and mirrors the image as the orientation of its EXIF says.
func orient(src *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	ow, oh := w, h
	if turn >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sx, sy int
			switch turn {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			out.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return out
}

// orientation is the one the EXIF of a JPEG says, from 1 to 8; 1, which is as
// it is stored, if it says none.
func orientation(data []byte) int {
	const exif = "Exif\x00\x00"
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		marker := data[i+1]
		if marker == 0xff { // padding
			i++
			continue
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xda || n < 2 || i+2+n > len(data) { // the image starts
			break
		}
		segment := data[i+4 : i+2+n]
		if marker == 0xe1 && bytes.HasPrefix(segment, []byte(exif)) {
			return tiffOrientation(segment[len(exif):])
		}
		i += 2 + n
	}
	return 1
}

// tiffOrientation looks for the tag in the first directory of the EXIF.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	at := uint64(order.Uint32(t[4:]))
	if at+2 > uint64(len(t)) {
		return 1
	}
	entries := t[at+2:]
	for range order.Uint16(t[at:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}
