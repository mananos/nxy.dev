package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

var (
	red    = color.RGBA{220, 20, 20, 255}
	green  = color.RGBA{20, 200, 20, 255}
	blue   = color.RGBA{20, 20, 220, 255}
	yellow = color.RGBA{220, 220, 20, 255}
)

// quadrants has a color in each corner: red, green, blue and yellow, as read.
func quadrants(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := red
			switch {
			case x >= w/2 && y >= h/2:
				c = yellow
			case x >= w/2:
				c = green
			case y >= h/2:
				c = blue
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func noise(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Uint32())
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	return img
}

func asPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func asJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func asGIF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func chunk(kind string, data []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	out = append(append(out, kind...), data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

// padded is a PNG taken to exactly size bytes with a chunk nobody reads.
func padded(t *testing.T, size int) []byte {
	t.Helper()
	b := asPNG(t, quadrants(40, 40))
	end := len(b) - 12
	pad := chunk("teXt", make([]byte, size-len(b)-12))
	return append(append(append([]byte{}, b[:end]...), pad...), b[end:]...)
}

// header is a PNG that only says its size.
func header(w, h int) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, uint32(w))
	ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(h))
	ihdr = append(ihdr, 8, 2, 0, 0, 0)
	return append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", ihdr)...)
}

// oriented adds to a JPEG the EXIF that says how it is to be turned.
func oriented(b []byte, order binary.ByteOrder, orientation int) []byte {
	mark := "II"
	if order == binary.BigEndian {
		mark = "MM"
	}
	tiff := make([]byte, 8+2+12+4)
	copy(tiff, mark)
	order.PutUint16(tiff[2:], 42)
	order.PutUint32(tiff[4:], 8)
	order.PutUint16(tiff[8:], 1)
	order.PutUint16(tiff[10:], 0x0112)
	order.PutUint16(tiff[12:], 3)
	order.PutUint32(tiff[14:], 1)
	order.PutUint16(tiff[18:], uint16(orientation))
	exif := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, b[:2]...)
	out = append(out, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
	out = append(out, exif...)
	return append(out, b[2:]...)
}

// webp is a WebP file that says its size in one of its three ways.
func webp(kind string, w, h, size int) []byte {
	var data []byte
	switch kind {
	case "VP8 ":
		data = []byte{0, 0, 0, 0x9d, 0x01, 0x2a}
		data = binary.LittleEndian.AppendUint16(data, uint16(w))
		data = binary.LittleEndian.AppendUint16(data, uint16(h))
	case "VP8L":
		data = binary.LittleEndian.AppendUint32([]byte{0x2f}, uint32(w-1)|uint32(h-1)<<14)
	case "VP8X":
		data = []byte{0, 0, 0, 0,
			byte(w - 1), byte((w - 1) >> 8), byte((w - 1) >> 16),
			byte(h - 1), byte((h - 1) >> 8), byte((h - 1) >> 16)}
	}
	if size > 0 {
		data = append(data, make([]byte, size-20-len(data))...)
	}
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(12+len(data)))
	out = append(out, "WEBP"+kind...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(data)))
	return append(out, data...)
}

// dib is what Windows leaves of a capture: an image with no file header.
func dib(img *image.RGBA, head, bpp int, fields, topDown bool) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]byte, head)
	le := binary.LittleEndian
	le.PutUint32(out, uint32(head))
	le.PutUint32(out[4:], uint32(w))
	height := int32(h)
	if topDown {
		height = -height
	}
	le.PutUint32(out[8:], uint32(height))
	le.PutUint16(out[12:], 1)
	le.PutUint16(out[14:], uint16(bpp))
	if fields {
		le.PutUint32(out[16:], 3)
		if head == 40 {
			out = append(out, make([]byte, 12)...)
		}
		le.PutUint32(out[40:], 0x00ff0000)
		le.PutUint32(out[44:], 0x0000ff00)
		le.PutUint32(out[48:], 0x000000ff)
	}
	stride := (w*bpp + 31) / 32 * 4
	for row := range h {
		y := h - 1 - row
		if topDown {
			y = row
		}
		line := make([]byte, stride)
		for x := range w {
			c := img.RGBAAt(x, y)
			copy(line[x*bpp/8:], []byte{c.B, c.G, c.R})
		}
		out = append(out, line...)
	}
	return out
}

func bmp(d []byte, offset int) []byte {
	out := binary.LittleEndian.AppendUint32([]byte("BM"), uint32(14+len(d)))
	out = append(out, 0, 0, 0, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(14+offset))
	return append(out, d...)
}

// corners checks the color near each corner of the data of an image: top left,
// top right, bottom left and bottom right.
func corners(t *testing.T, name string, data []byte, want [4]color.RGBA) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for i, p := range []image.Point{{w / 8, h / 8}, {w * 7 / 8, h / 8}, {w / 8, h * 7 / 8}, {w * 7 / 8, h * 7 / 8}} {
		// the average of a block: a GIF mixes its colors pixel by pixel
		var r, g, bl int
		for y := range 4 {
			for x := range 4 {
				pr, pg, pb, _ := img.At(b.Min.X+p.X+x, b.Min.Y+p.Y+y).RGBA()
				r, g, bl = r+int(pr>>8), g+int(pg>>8), bl+int(pb>>8)
			}
		}
		r, g, bl = r/16, g/16, bl/16
		near := func(got int, want uint8) bool { d := got - int(want); return d > -40 && d < 40 }
		if !near(r, want[i].R) || !near(g, want[i].G) || !near(bl, want[i].B) {
			t.Errorf("%s: corner %d is %d %d %d, want %v", name, i, r, g, bl, want[i])
		}
	}
}

func TestFit(t *testing.T) {
	upright := [4]color.RGBA{red, green, blue, yellow}
	small := quadrants(40, 30)

	// what is within the limits goes as it is
	for name, c := range map[string]struct {
		data []byte
		kind string
		w, h int
	}{
		"png":           {asPNG(t, small), "image/png", 40, 30},
		"jpeg":          {asJPEG(t, small), "image/jpeg", 40, 30},
		"gif":           {asGIF(t, small), "image/gif", 40, 30},
		"webp lossy":    {webp("VP8 ", 40, 30, 0), "image/webp", 40, 30},
		"webp lossless": {webp("VP8L", 40, 30, 0), "image/webp", 40, 30},
		"webp extended": {webp("VP8X", 2000, 2000, 0), "image/webp", 2000, 2000},
		"webp of 3 MB":  {webp("VP8X", 40, 30, MaxBytes), "image/webp", 40, 30},
		"side of 2000":  {asPNG(t, quadrants(MaxSide, 10)), "image/png", MaxSide, 10},
		"png of 3 MB":   {padded(t, MaxBytes), "image/png", 40, 40},
		"turned jpeg":   {oriented(asJPEG(t, small), binary.BigEndian, 6), "image/jpeg", 30, 40},
	} {
		got, err := Fit(c.data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Type != c.kind || got.Width != c.w || got.Height != c.h || got.WasWidth != 0 || got.WasHeight != 0 {
			t.Errorf("%s: %s %dx%d, was %dx%d", name, got.Type, got.Width, got.Height, got.WasWidth, got.WasHeight)
		}
		if !bytes.Equal(got.Data, c.data) {
			t.Errorf("%s: the data changed", name)
		}
	}

	// what is past them is shrunk, and says the size it had
	for name, c := range map[string]struct {
		data         []byte
		kind         string
		w, h, ww, wh int
	}{
		"wide png":    {asPNG(t, quadrants(5120, 2880)), "image/png", 2000, 1125, 5120, 2880},
		"tall jpeg":   {asJPEG(t, quadrants(1000, 3000)), "image/jpeg", 667, 2000, 1000, 3000},
		"wide gif":    {asGIF(t, quadrants(2001, 1000)), "image/png", 2000, 1000, 2001, 1000},
		"heavy png":   {asPNG(t, noise(1100, 1100)), "image/jpeg", 1100, 1100, 0, 0},
		"over 3 MB":   {padded(t, MaxBytes+1), "image/png", 40, 40, 0, 0},
		"wide bitmap": {bmp(dib(quadrants(2400, 1200), 40, 24, false, false), 40), "image/png", 2000, 1000, 2400, 1200},
	} {
		got, err := Fit(c.data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Type != c.kind || got.Width != c.w || got.Height != c.h || got.WasWidth != c.ww || got.WasHeight != c.wh {
			t.Errorf("%s: %s %dx%d, was %dx%d", name, got.Type, got.Width, got.Height, got.WasWidth, got.WasHeight)
		}
		if len(got.Data) > MaxBytes {
			t.Errorf("%s: %d bytes", name, len(got.Data))
		}
		made, _, err := image.DecodeConfig(bytes.NewReader(got.Data))
		if err != nil || made.Width != c.w || made.Height != c.h {
			t.Errorf("%s: the data are %dx%d: %v", name, made.Width, made.Height, err)
		}
		if name != "heavy png" {
			corners(t, name, got.Data, upright)
		}
	}

	// the orientation of the EXIF: where each corner of the stored one ends up
	stored := asJPEG(t, quadrants(2400, 1200))
	for o, want := range map[int][4]color.RGBA{
		1: {red, green, blue, yellow},
		2: {green, red, yellow, blue},
		3: {yellow, blue, green, red},
		4: {blue, yellow, red, green},
		5: {red, blue, green, yellow},
		6: {blue, red, yellow, green},
		7: {yellow, green, blue, red},
		8: {green, yellow, red, blue},
	} {
		order := binary.ByteOrder(binary.LittleEndian)
		if o%2 == 0 {
			order = binary.BigEndian
		}
		got, err := Fit(oriented(stored, order, o))
		if err != nil {
			t.Errorf("orientation %d: %v", o, err)
			continue
		}
		w, h, ww, wh := 2000, 1000, 2400, 1200
		if o >= 5 {
			w, h, ww, wh = h, w, wh, ww
		}
		if got.Width != w || got.Height != h || got.WasWidth != ww || got.WasHeight != wh {
			t.Errorf("orientation %d: %dx%d, was %dx%d", o, got.Width, got.Height, got.WasWidth, got.WasHeight)
		}
		corners(t, "orientation", got.Data, want)
	}

	// a bitmap, of a file or of a capture, becomes a PNG
	for name, data := range map[string][]byte{
		"file of 24 bits":     bmp(dib(small, 40, 24, false, false), 40),
		"file of 32 bits":     bmp(dib(small, 40, 32, false, false), 40),
		"capture":             dib(small, 40, 32, true, false),
		"capture of 24 bits":  dib(small, 40, 24, false, false),
		"capture of version5": dib(small, 124, 32, true, false),
		"rows from the top":   dib(small, 40, 32, false, true),
		"odd width":           dib(quadrants(41, 30), 40, 24, false, false),
	} {
		got, err := Fit(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Type != "image/png" || got.Height != 30 || got.WasWidth != 0 {
			t.Errorf("%s: %s %dx%d, was %dx%d", name, got.Type, got.Width, got.Height, got.WasWidth, got.WasHeight)
		}
		corners(t, name, got.Data, upright)
		if img, err := png.Decode(bytes.NewReader(got.Data)); err == nil {
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0xffff {
				t.Errorf("%s: not opaque", name)
			}
		}
	}

	cut := func(b []byte) []byte { return b[:len(b)*2/3] }
	for name, c := range map[string]struct {
		data []byte
		key  string
	}{
		"over 50 megapixels": {header(10000, 5001), "picture.too_big"},
		"huge sides":         {header(1<<20, 1<<20), "picture.too_big"},
		"huge bitmap":        {dib(small, 40, 32, false, false)[:40], "picture.unreadable"},
		"wide webp":          {webp("VP8X", 2001, 10, 0), "picture.webp_big"},
		"heavy webp":         {webp("VP8X", 40, 30, MaxBytes+2), "picture.webp_big"},
		"immense webp":       {webp("VP8X", 10000, 5001, 0), "picture.too_big"},
		"cut png":            {cut(asPNG(t, small)), "picture.unreadable"},
		"cut jpeg":           {cut(asJPEG(t, small)), "picture.unreadable"},
		"cut gif":            {cut(asGIF(t, small)), "picture.unreadable"},
		"cut webp":           {cut(webp("VP8X", 40, 30, 100)), "picture.unreadable"},
		"cut bitmap":         {cut(dib(small, 40, 32, true, false)), "picture.unreadable"},
		"only a header":      {header(40, 30), "picture.unreadable"},
		"text":               {[]byte("hello, this is not an image"), "picture.unknown"},
		"nothing":            {nil, "picture.unknown"},
	} {
		if _, err := Fit(c.data); !errors.Is(err, words.NewFault(c.key)) {
			t.Errorf("%s: %v, want %s", name, err, c.key)
		}
	}

	// each rejection says why, in both languages
	for _, lang := range []string{"es", "en"} {
		w := words.New(lang)
		for _, data := range [][]byte{header(10000, 5001), webp("VP8X", 2001, 10, 0), header(40, 30), nil} {
			_, err := Fit(data)
			if said := w.Error(err); said == "" || bytes.ContainsAny([]byte(said), "{}") || bytes.HasPrefix([]byte(said), []byte("picture.")) {
				t.Errorf("%s: %q", lang, said)
			}
		}
	}
}
