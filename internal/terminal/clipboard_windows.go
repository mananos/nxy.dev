package terminal

import (
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// x/sys does not wrap the clipboard.
var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboardData = user32.NewProc("SetClipboardData")
	closeClipboard   = user32.NewProc("CloseClipboard")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
)

const (
	unicodeText = 13 // CF_UNICODETEXT
	moveable    = 2  // GMEM_MOVEABLE
)

// systemCopy puts text in the clipboard of Windows.
func systemCopy(text string) (bool, error) {
	// the clipboard is of the thread that opens it
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return true, setClipboard(text)
}

func setClipboard(text string) error {
	chars, err := windows.UTF16FromString(strings.ReplaceAll(strings.ReplaceAll(text, "\x00", ""), "\n", "\r\n"))
	if err != nil {
		return err
	}
	// another program may have it open for a moment
	for tries := 0; ; tries++ {
		ok, _, err := openClipboard.Call(0)
		if ok != 0 {
			break
		}
		if tries == 20 {
			return fmt.Errorf("%s: %w", openClipboard.Name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer closeClipboard.Call()
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return fmt.Errorf("%s: %w", emptyClipboard.Name, err)
	}
	size := uintptr(len(chars)) * unsafe.Sizeof(chars[0])
	memory, _, err := globalAlloc.Call(moveable, size)
	if memory == 0 {
		return fmt.Errorf("%s: %w", globalAlloc.Name, err)
	}
	at, _, err := globalLock.Call(memory)
	if at == 0 {
		globalFree.Call(memory)
		return fmt.Errorf("%s: %w", globalLock.Name, err)
	}
	moveMemory.Call(at, uintptr(unsafe.Pointer(&chars[0])), size)
	globalUnlock.Call(memory)
	// once taken, the memory is of the system
	if ok, _, err := setClipboardData.Call(unicodeText, memory); ok == 0 {
		globalFree.Call(memory)
		return fmt.Errorf("%s: %w", setClipboardData.Name, err)
	}
	return nil
}
