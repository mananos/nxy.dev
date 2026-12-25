package terminal

import (
	"bytes"
	"encoding/binary"
	"math"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// x/sys does not wrap these.
var (
	getConsoleTitle = kernel32.NewProc("GetConsoleTitleW")
	setConsoleTitle = kernel32.NewProc("SetConsoleTitleW")
	winmm           = windows.NewLazySystemDLL("winmm.dll")
	playSound       = winmm.NewProc("PlaySoundW")
)

// of PlaySound
const (
	soundAsync     = 0x1
	soundNoDefault = 0x2
	soundMemory    = 0x4
)

// console is the window of the console. What fails is left as it is: a title or
// a sound is no reason to stop.
type console struct {
	was  [1024]uint16
	kept bool
}

func newWindow(*Terminal) window { return &console{} }

func (c *console) keep() {
	clear(c.was[:])
	// 0 is also an empty title, which tells no error apart: it is given back too
	_, _, _ = getConsoleTitle.Call(uintptr(unsafe.Pointer(&c.was[0])), uintptr(len(c.was)-1))
	c.kept = true
}

func (c *console) set(title string) {
	if text, err := windows.UTF16PtrFromString(title); err == nil {
		_, _, _ = setConsoleTitle.Call(uintptr(unsafe.Pointer(text)))
	}
}

func (c *console) back() {
	if c.kept {
		_, _, _ = setConsoleTitle.Call(uintptr(unsafe.Pointer(&c.was[0])))
	}
}

// tone is a WAV of nxy's own, made once. It stays in memory: it is read while it
// sounds.
var tone = sync.OnceValue(wave)

// The tone: short and low, with a soft start and end so that it does not click.
const (
	toneRate    = 22050 // samples a second
	toneSamples = toneRate * 16 / 100
	toneFade    = toneRate * 3 / 100
	tonePitch   = 392.0 // Hz
	toneVolume  = 0.12  // of the loudest
)

// wave is the tone as a WAV file: one channel of 16 bits.
func wave() []byte {
	const size = toneSamples * 2
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) } // a buffer takes all
	b.WriteString("RIFF")
	put(uint32(36 + size))
	b.WriteString("WAVEfmt ")
	put(uint32(16))           // of what follows about the format
	put(uint16(1))            // PCM
	put(uint16(1))            // channels
	put(uint32(toneRate))     // samples a second
	put(uint32(toneRate * 2)) // bytes a second
	put(uint16(2))            // bytes a sample
	put(uint16(16))           // bits a sample
	b.WriteString("data")
	put(uint32(size))
	for i := range toneSamples {
		fade := min(1, float64(min(i, toneSamples-1-i))/toneFade)
		put(int16(math.Sin(2*math.Pi*tonePitch*float64(i)/toneRate) * fade * toneVolume * math.MaxInt16))
	}
	return b.Bytes()
}

func (c *console) chime() {
	sound := tone()
	_, _, _ = playSound.Call(uintptr(unsafe.Pointer(&sound[0])), 0, soundMemory|soundAsync|soundNoDefault)
}
