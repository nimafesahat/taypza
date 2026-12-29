//go:build windows

package injection

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	inputKeyboard   = 1
	keyEventUnicode = 0x0004
	keyEventKeyUp   = 0x0002
)

var unicodeKeyInterval = 10 * time.Millisecond

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	getForegroundWindowProc = user32.NewProc("GetForegroundWindow")
	isWindowProc            = user32.NewProc("IsWindow")
	sendInputProc           = user32.NewProc("SendInput")
)

type systemInjector struct {
	mu         sync.Mutex
	next       uint64
	currentID  uintptr
	currentGen uint64
}

type keyboardInput struct {
	virtualKey uint16
	scan       uint16
	flags      uint32
	time       uint32
	extraInfo  uintptr
}

// mouseInput provides the full size/alignment of the Win32 INPUT union.
type mouseInput struct {
	dx        int32
	dy        int32
	mouseData uint32
	flags     uint32
	time      uint32
	extraInfo uintptr
}

type nativeInput struct {
	typeID uint32
	data   mouseInput
}

func NewSystemInjector() Injector { return &systemInjector{} }

func (i *systemInjector) CaptureTarget() (Target, error) {
	hwnd, _, _ := getForegroundWindowProc.Call()
	if hwnd == 0 {
		return Target{}, errors.New("Windows did not report a foreground window")
	}
	i.mu.Lock()
	i.next++
	i.currentID, i.currentGen = hwnd, i.next
	target := Target{NativeID: strconv.FormatUint(uint64(hwnd), 16), Generation: i.next}
	i.mu.Unlock()
	return target, nil
}

func (i *systemInjector) Insert(target Target, text string) error {
	if text == "" {
		return nil
	}
	hwnd, err := strconv.ParseUint(target.NativeID, 16, 64)
	if err != nil || hwnd == 0 {
		return fmt.Errorf("invalid Windows insertion target")
	}
	i.mu.Lock()
	validGeneration := target.Generation != 0 && target.Generation == i.currentGen && uintptr(hwnd) == i.currentID
	i.mu.Unlock()
	if !validGeneration {
		return ErrFocusChanged
	}
	isWindow, _, _ := isWindowProc.Call(uintptr(hwnd))
	foreground, _, _ := getForegroundWindowProc.Call()
	if isWindow == 0 || foreground != uintptr(hwnd) {
		return ErrFocusChanged
	}

	units := unicodeUnits(text)
	if len(units) == 0 {
		return nil
	}
	// Send one character per SendInput call with a short gap. Windows 11's
	// Notepad (RichEditD2DPT) repeats or drops characters when KEYEVENTF_UNICODE
	// events arrive in bursts; 10 ms between characters keeps RichEdit intact.
	var inputs [2]nativeInput
	for index, unit := range units {
		foreground, _, _ := getForegroundWindowProc.Call()
		if foreground != uintptr(hwnd) {
			return ErrFocusChanged
		}
		inputs[0] = nativeInput{}
		inputs[0].typeID = inputKeyboard
		(*keyboardInput)(unsafe.Pointer(&inputs[0].data)).scan = unit
		(*keyboardInput)(unsafe.Pointer(&inputs[0].data)).flags = keyEventUnicode
		inputs[1] = inputs[0]
		(*keyboardInput)(unsafe.Pointer(&inputs[1].data)).flags = keyEventUnicode | keyEventKeyUp
		sent, _, callErr := sendInputProc.Call(
			uintptr(len(inputs)),
			uintptr(unsafe.Pointer(&inputs[0])),
			unsafe.Sizeof(inputs[0]),
		)
		runtime.KeepAlive(inputs)
		if sent != uintptr(len(inputs)) {
			if callErr == syscall.Errno(0) {
				callErr = errors.New("SendInput accepted fewer Unicode key events than requested; Windows may have blocked the request")
			}
			return fmt.Errorf("inject Unicode text: sent %d of %d keyboard events at character %d: %w", sent, len(inputs), index, callErr)
		}
		if index+1 < len(units) {
			time.Sleep(unicodeKeyInterval)
		}
	}
	return nil
}
