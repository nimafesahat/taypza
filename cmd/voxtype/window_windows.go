//go:build windows

package main

import (
	"log"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	gwlExStyle       = ^uintptr(19) // GWL_EXSTYLE (-20) in pointer-sized unsigned form.
	exNoActivate     = 0x08000000
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoActivate    = 0x0010
	swpFrameChanged  = 0x0020
	swpNoZOrder      = 0x0004
	swpNoOwnerZOrder = 0x0200
	wmMouseActivate  = 0x0021
	maNoActivate     = 3 // Do not activate the window and do not discard the click.
	subclassID       = 0x5459505A
)

var (
	user32Window      = syscall.NewLazyDLL("user32.dll")
	comctl32Window    = syscall.NewLazyDLL("comctl32.dll")
	findWindowW       = user32Window.NewProc("FindWindowW")
	getWindowLongPtrW = user32Window.NewProc("GetWindowLongPtrW")
	setWindowLongPtrW = user32Window.NewProc("SetWindowLongPtrW")
	setWindowPos      = user32Window.NewProc("SetWindowPos")
	setWindowSubclass = comctl32Window.NewProc("SetWindowSubclass")
	defSubclassProc   = comctl32Window.NewProc("DefSubclassProc")

	mouseActivateCallback = syscall.NewCallback(windowSubclassProc)
)

// showFloatingWindow uses Wails' own Show method so its internal visibility
// state and WebView2 controller are both shown. WS_EX_NOACTIVATE is applied
// only for that transition, then removed; keeping it permanently can interfere
// with WebView2 focus and interactive controls. WM_MOUSEACTIVATE prevents later
// mouse clicks from activating the top-level widget while still passing clicks
// through to its web content.
func showFloatingWindow(window *application.WebviewWindow) {
	if window == nil {
		return
	}

	var hwnd uintptr
	var addedNoActivate bool

	// Resolve and prepare the native HWND before asking Wails to show the
	// window. If lookup fails, that must not prevent Wails from showing its
	// WebView; the lookup is only an enhancement for non-activation behavior.
	application.InvokeSync(func() {
		title, err := syscall.UTF16PtrFromString(appName)
		if err != nil {
			log.Printf("Taypza: prepare floating window title: %v", err)
			return
		}
		found, _, callErr := findWindowW.Call(0, uintptr(unsafe.Pointer(title)))
		if found == 0 {
			log.Printf("Taypza: could not locate Wails window HWND before show; showing through Wails anyway: %v", callErr)
			return
		}
		hwnd = found

		style, _, _ := getWindowLongPtrW.Call(hwnd, gwlExStyle)
		if style&exNoActivate == 0 {
			previous, _, setErr := setWindowLongPtrW.Call(hwnd, gwlExStyle, style|exNoActivate)
			if previous == 0 && setErr != syscall.Errno(0) {
				log.Printf("Taypza: temporarily prevent activation while showing: %v", setErr)
			} else {
				addedNoActivate = true
				// Extended-style changes are cached by Windows until the frame is
				// refreshed. Apply the temporary non-activation style before Show.
				if ok, _, frameErr := setWindowPos.Call(
					hwnd, 0, 0, 0, 0, 0,
					uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged),
				); ok == 0 {
					log.Printf("Taypza: apply temporary non-activating window style: %v", frameErr)
				}
			}
		}
		installMouseActivateHandler(hwnd)
	})

	// Always use Wails' own Show method. It updates Wails' visibility flags and
	// explicitly shows the Chromium/WebView2 controller. Do not replace this
	// with ShowWindow/SetWindowPos: that can reveal an empty native surface.
	window.Show()

	application.InvokeSync(func() {
		// If the pre-show lookup failed, try once more now that Wails has made
		// the top-level native window visible. Failure here must not blank the
		// widget: the WebView has already been shown by Wails above.
		if hwnd == 0 {
			title, err := syscall.UTF16PtrFromString(appName)
			if err == nil {
				found, _, _ := findWindowW.Call(0, uintptr(unsafe.Pointer(title)))
				hwnd = found
			}
		}
		if hwnd == 0 {
			log.Printf("Taypza: widget is shown, but its HWND could not be found; non-activating click behavior is unavailable")
			return
		}

		installMouseActivateHandler(hwnd)

		// Remove only the temporary style added by this call. If the style was
		// already present, leave the window's original configuration untouched.
		if addedNoActivate {
			style, _, _ := getWindowLongPtrW.Call(hwnd, gwlExStyle)
			previous, _, setErr := setWindowLongPtrW.Call(hwnd, gwlExStyle, style&^uintptr(exNoActivate))
			if previous == 0 && setErr != syscall.Errno(0) {
				log.Printf("Taypza: restore normal window activation style: %v", setErr)
			} else if ok, _, frameErr := setWindowPos.Call(
				hwnd, 0, 0, 0, 0, 0,
				uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged),
			); ok == 0 {
				log.Printf("Taypza: refresh window after restoring activation style: %v", frameErr)
			}
		}

		// Wails already configures this as topmost. Reassert the z-order without
		// activating it, and do not change the widget's geometry.
		if ok, _, positionErr := setWindowPos.Call(
			hwnd,
			^uintptr(0), // HWND_TOPMOST
			0, 0, 0, 0,
			uintptr(swpNoSize|swpNoMove|swpNoActivate|swpNoOwnerZOrder|swpFrameChanged),
		); ok == 0 {
			log.Printf("Taypza: keep floating window above target without activation: %v", positionErr)
		}
	})
}

func installMouseActivateHandler(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if ok, _, subclassErr := setWindowSubclass.Call(hwnd, mouseActivateCallback, subclassID, 0); ok == 0 {
		log.Printf("Taypza: install non-activating click handler: %v", subclassErr)
	}
}

func windowSubclassProc(hwnd, message, wParam, lParam, _subclassID, _refData uintptr) uintptr {
	if uint32(message) == wmMouseActivate {
		return maNoActivate
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	return result
}
