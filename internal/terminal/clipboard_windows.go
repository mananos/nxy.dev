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
	user32            = windows.NewLazySystemDLL("user32.dll")
	openClipboard     = user32.NewProc("OpenClipboard")
	emptyClipboard    = user32.NewProc("EmptyClipboard")
	setClipboardData  = user32.NewProc("SetClipboardData")
	getClipboardData  = user32.NewProc("GetClipboardData")
	isFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	closeClipboard    = user32.NewProc("CloseClipboard")
	globalAlloc       = kernel32.NewProc("GlobalAlloc")
	globalFree        = kernel32.NewProc("GlobalFree")
	globalLock        = kernel32.NewProc("GlobalLock")
	globalUnlock      = kernel32.NewProc("GlobalUnlock")
	globalSize        = kernel32.NewProc("GlobalSize")
	moveMemory        = kernel32.NewProc("RtlMoveMemory")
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

// systemPaste reads the text of the clipboard of Windows, which has no other
// selection.
func systemPaste(selection bool) (string, bool, error) {
	if selection {
		return "", true, nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	text, err := getClipboard()
	return text, true, err
}

// openRetrying opens the clipboard, which another program may have open for a moment.
func openRetrying() error {
	for tries := 0; ; tries++ {
		ok, _, err := openClipboard.Call(0)
		if ok != 0 {
			return nil
		}
		if tries == 20 {
			return fmt.Errorf("%s: %w", openClipboard.Name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// getClipboard is the text of the clipboard, empty if it holds none, and cut a
// little after mostPasted.
func getClipboard() (string, error) {
	if err := openRetrying(); err != nil {
		return "", err
	}
	defer closeClipboard.Call()
	if ok, _, _ := isFormatAvailable.Call(unicodeText); ok == 0 {
		return "", nil
	}
	memory, _, err := getClipboardData.Call(unicodeText)
	if memory == 0 {
		return "", fmt.Errorf("%s: %w", getClipboardData.Name, err)
	}
	at, _, err := globalLock.Call(memory)
	if at == 0 {
		return "", fmt.Errorf("%s: %w", globalLock.Name, err)
	}
	defer globalUnlock.Call(memory)
	size, _, _ := globalSize.Call(memory)
	chars := make([]uint16, min(int(size)/2, mostPasted+2))
	if len(chars) == 0 {
		return "", nil
	}
	moveMemory.Call(uintptr(unsafe.Pointer(&chars[0])), at, uintptr(len(chars))*unsafe.Sizeof(chars[0]))
	return windows.UTF16ToString(chars), nil
}

func setClipboard(text string) error {
	chars, err := windows.UTF16FromString(strings.ReplaceAll(strings.ReplaceAll(text, "\x00", ""), "\n", "\r\n"))
	if err != nil {
		return err
	}
	if err := openRetrying(); err != nil {
		return err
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
