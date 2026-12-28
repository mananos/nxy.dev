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

// The tones: short, with a soft start and end so that they do not click.
const (
	toneRate = 22050 // samples a second
	toneFade = toneRate * 3 / 100
)

// note is a stretch of a tone; with no volume, a silence.
type note struct {
	millis int
	pitch  float64 // Hz
	volume float64 // of the loudest
}

// The WAVs of nxy's own, one a tone, each made once. They stay in memory: one is
// read while it sounds.
var (
	softWave   = sync.OnceValue(func() []byte { return wav(note{160, 392, 0.12}) })
	lowWave    = sync.OnceValue(func() []byte { return wav(note{280, 196, 0.18}) })
	doubleWave = sync.OnceValue(func() []byte {
		beep := note{90, 523, 0.12}
		return wav(beep, note{millis: 70}, beep)
	})
)

// wave is the WAV of a tone; an unknown one is the soft one.
func wave(tone string) []byte {
	switch tone {
	case "low":
		return lowWave()
	case "double":
		return doubleWave()
	}
	return softWave()
}

// wav is the notes, one after another, as a WAV file: one channel of 16 bits.
func wav(notes ...note) []byte {
	var samples []int16
	for _, n := range notes {
		count := toneRate * n.millis / 1000
		for i := range count {
			fade := min(1, float64(min(i, count-1-i))/toneFade)
			samples = append(samples, int16(math.Sin(2*math.Pi*n.pitch*float64(i)/toneRate)*fade*n.volume*math.MaxInt16))
		}
	}
	size := len(samples) * 2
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
	put(samples)
	return b.Bytes()
}

func (c *console) chime(tone string) {
	sound := wave(tone)
	_, _, _ = playSound.Call(uintptr(unsafe.Pointer(&sound[0])), 0, soundMemory|soundAsync|soundNoDefault)
}
