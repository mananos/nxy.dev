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
	registerFormat    = user32.NewProc("RegisterClipboardFormatW")
	globalAlloc       = kernel32.NewProc("GlobalAlloc")
	globalFree        = kernel32.NewProc("GlobalFree")
	globalLock        = kernel32.NewProc("GlobalLock")
	globalUnlock      = kernel32.NewProc("GlobalUnlock")
	globalSize        = kernel32.NewProc("GlobalSize")
	moveMemory        = kernel32.NewProc("RtlMoveMemory")
)

const (
	dib         = 8  // CF_DIB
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

// systemPaste reads the clipboard of Windows, which has no other selection.
func systemPaste(selection bool) (string, []byte, error) {
	if selection {
		return "", nil, nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return getClipboard()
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

// getClipboard is the text of the clipboard or, without one, the bytes of its
// image: the PNG if a program left one, else the DIB, which Windows makes of any
// bitmap. Each is cut a little after the most that is taken.
func getClipboard() (string, []byte, error) {
	if err := openRetrying(); err != nil {
		return "", nil, err
	}
	defer closeClipboard.Call()
	raw, err := clipboardData(unicodeText, 2*(mostPasted+2))
	if err != nil {
		return "", nil, err
	}
	if len(raw) >= 2 {
		if text := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&raw[0])), len(raw)/2)); text != "" {
			return text, nil, nil
		}
	}
	name, err := windows.UTF16PtrFromString("PNG")
	if err != nil {
		return "", nil, err
	}
	if format, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(name))); format != 0 {
		// if it cannot be read there is still the DIB
		if image, err := clipboardData(format, mostPastedImage+1); err == nil && len(image) > 0 {
			return "", image, nil
		}
	}
	image, err := clipboardData(dib, mostPastedImage+1)
	return "", image, err
}

// clipboardData copies up to most bytes of what the open clipboard holds in a
// format, nothing if it has none: the memory is of the system once it is closed.
func clipboardData(format uintptr, most int) ([]byte, error) {
	if ok, _, _ := isFormatAvailable.Call(format); ok == 0 {
		return nil, nil
	}
	memory, _, err := getClipboardData.Call(format)
	if memory == 0 {
		return nil, fmt.Errorf("%s: %w", getClipboardData.Name, err)
	}
	at, _, err := globalLock.Call(memory)
	if at == 0 {
		return nil, fmt.Errorf("%s: %w", globalLock.Name, err)
	}
	defer globalUnlock.Call(memory)
	size, _, _ := globalSize.Call(memory)
	data := make([]byte, min(int(size), most))
	if len(data) == 0 {
		return nil, nil
	}
	moveMemory.Call(uintptr(unsafe.Pointer(&data[0])), at, uintptr(len(data)))
	return data, nil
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
