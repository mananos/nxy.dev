package picture

import (
	"encoding/binary"
	"errors"
	"image"
	"math/bits"
	"slices"
)

var errBroken = errors.ErrUnsupported

// fileHeader is what a BMP file has before the DIB, which is all the clipboard
// of Windows gives.
const fileHeader = 14

// bitmap is what the header of a DIB says.
type bitmap struct {
	w, h, bpp int
	topDown   bool
	masks     [4]uint32 // red, green, blue and alpha
	start     uint64    // where the pixels are, when no file header says it
}

// isDIB reports whether the data start with the header of a DIB.
func isDIB(d []byte) bool {
	return len(d) >= 16 && slices.Contains([]uint32{40, 52, 56, 108, 124}, binary.LittleEndian.Uint32(d)) &&
		binary.LittleEndian.Uint16(d[12:]) == 1
}

// readDIB reads a header of 24 or 32 bits, plain or with masks.
func readDIB(d []byte) (bitmap, error) {
	var b bitmap
	if !isDIB(d) {
		return b, errBroken
	}
	le := binary.LittleEndian
	head := int(le.Uint32(d))
	if len(d) < head {
		return b, errBroken
	}
	b.w = int(int32(le.Uint32(d[4:])))
	b.h = int(int32(le.Uint32(d[8:])))
	if b.h < 0 { // its rows go from the top
		b.h, b.topDown = -b.h, true
	}
	b.bpp = int(le.Uint16(d[14:]))
	compression, palette := le.Uint32(d[16:]), uint64(le.Uint32(d[32:]))
	b.masks = [4]uint32{0x00ff0000, 0x0000ff00, 0x000000ff}
	b.start = uint64(head) + 4*palette
	switch {
	case compression == 0 && (b.bpp == 24 || b.bpp == 32):
	case compression == 3 && b.bpp == 32: // BI_BITFIELDS
		if len(d) < 52 {
			return b, errBroken
		}
		for i := range 3 {
			b.masks[i] = le.Uint32(d[40+4*i:])
		}
		if head == 40 { // the masks come after the header
			b.start += 12
		}
		if head >= 56 {
			b.masks[3] = le.Uint32(d[52:])
		}
	default:
		return b, errBroken
	}
	return b, nil
}

func dibSize(d []byte) (int, int, error) {
	b, err := readDIB(d)
	return b.w, b.h, err
}

func fileSize(data []byte) (int, int, error) { return dibSize(data[fileHeader:]) }

func dibDecode(d []byte) (image.Image, error) {
	b, err := readDIB(d)
	if err != nil {
		return nil, err
	}
	return b.pixels(d, b.start)
}

func fileDecode(data []byte) (image.Image, error) {
	b, err := readDIB(data[fileHeader:])
	if err != nil {
		return nil, err
	}
	return b.pixels(data, uint64(binary.LittleEndian.Uint32(data[10:])))
}

// pixels reads the rows from start. The sides were already checked against
// MaxPixels.
func (b bitmap) pixels(d []byte, start uint64) (image.Image, error) {
	stride := (b.w*b.bpp + 31) / 32 * 4
	if start > uint64(len(d)) || uint64(stride)*uint64(b.h) > uint64(len(d))-start {
		return nil, errBroken
	}
	img := image.NewNRGBA(image.Rect(0, 0, b.w, b.h))
	step, seen := b.bpp/8, false
	for row := range b.h {
		y := b.h - 1 - row
		if b.topDown {
			y = row
		}
		line := d[int(start)+row*stride:]
		out := img.Pix[img.PixOffset(0, y):]
		for x := range b.w {
			p := line[x*step:]
			v := uint32(p[0]) | uint32(p[1])<<8 | uint32(p[2])<<16
			if step == 4 {
				v |= uint32(p[3]) << 24
			}
			for i, mask := range b.masks {
				out[4*x+i] = channel(v, mask)
			}
			seen = seen || out[4*x+3] != 0
		}
	}
	// no alpha, or all of it zero as captures leave it, is an opaque image
	if !seen {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 0xff
		}
	}
	return img, nil
}

// channel is the part of a pixel a mask covers, taken to 8 bits.
func channel(v, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	shift := bits.TrailingZeros32(mask)
	return uint8(uint64((v&mask)>>shift) * 255 / uint64(mask>>shift))
}

// webpSize reads the sides of a WebP, in any of its three ways of saying them.
func webpSize(d []byte) (int, int, error) {
	le := binary.LittleEndian
	// shorter than it says it is, it was cut
	if len(d) < 25 || uint64(len(d)) < 8+uint64(le.Uint32(d[4:])) {
		return 0, 0, errBroken
	}
	u24 := func(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }
	switch kind := string(d[12:16]); {
	case kind == "VP8 " && len(d) >= 30 && string(d[23:26]) == "\x9d\x01\x2a":
		return int(le.Uint16(d[26:]) & 0x3fff), int(le.Uint16(d[28:]) & 0x3fff), nil
	case kind == "VP8L" && d[20] == 0x2f:
		v := le.Uint32(d[21:])
		return int(v&0x3fff) + 1, int(v>>14&0x3fff) + 1, nil
	case kind == "VP8X" && len(d) >= 30:
		return u24(d[24:]) + 1, u24(d[27:]) + 1, nil
	}
	return 0, 0, errBroken
}
