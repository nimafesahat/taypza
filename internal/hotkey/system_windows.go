//go:build windows

package hotkey

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmHotkey      = 0x0312
	wmQuit        = 0x0012
	pmNoRemove    = 0x0000
	modNoRepeat   = 0x4000
	startHotkeyID = 0x5641
	stopHotkeyID  = 0x5642
)

var (
	user32                 = syscall.NewLazyDLL("user32.dll")
	registerHotKeyProc     = user32.NewProc("RegisterHotKey")
	unregisterHotKeyProc   = user32.NewProc("UnregisterHotKey")
	getMessageProc         = user32.NewProc("GetMessageW")
	peekMessageProc        = user32.NewProc("PeekMessageW")
	postThreadMessageProc  = user32.NewProc("PostThreadMessageW")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	getCurrentThreadIDProc = kernel32.NewProc("GetCurrentThreadId")
)

type point struct {
	x int32
	y int32
}

// msg follows the Win32 MSG layout on both 32-bit and 64-bit Windows.
type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type systemManager struct {
	mu       sync.Mutex
	started  bool
	threadID uint32
	done     chan struct{}
	loopErr  error
}

func NewSystem() Manager { return &systemManager{} }

func (m *systemManager) Start(config Config, handler Handler) error {
	if handler == nil {
		return fmt.Errorf("global hotkey handler is required")
	}
	start, stop, err := validateConfig(config)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return fmt.Errorf("global hotkeys are already registered")
	}
	done := make(chan struct{})
	ready := make(chan error, 1)
	m.started, m.done, m.loopErr = true, done, nil
	m.mu.Unlock()

	go m.messageLoop(start, stop, handler, ready, done)
	if err := <-ready; err != nil {
		m.mu.Lock()
		m.started, m.threadID, m.done = false, 0, nil
		m.mu.Unlock()
		return err
	}
	return nil
}

func (m *systemManager) messageLoop(start, stop parsedShortcut, handler Handler, ready chan<- error, done chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(done)

	threadID, _, _ := getCurrentThreadIDProc.Call()
	var message msg
	// A thread message queue is created lazily. Force it to exist before
	// RegisterHotKey and before Start returns its thread ID to Close.
	peekMessageProc.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, pmNoRemove)
	if err := register(startHotkeyID, start); err != nil {
		ready <- err
		return
	}
	if err := register(stopHotkeyID, stop); err != nil {
		ready <- errors.Join(err, unregister(startHotkeyID))
		return
	}
	m.mu.Lock()
	m.threadID = uint32(threadID)
	m.mu.Unlock()
	ready <- nil

	defer func() {
		cleanupErr := errors.Join(unregister(stopHotkeyID), unregister(startHotkeyID))
		m.mu.Lock()
		m.started, m.threadID = false, 0
		m.loopErr = errors.Join(m.loopErr, cleanupErr)
		m.mu.Unlock()
	}()
	for {
		result, _, callErr := getMessageProc.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case -1:
			// WM_QUIT is returned as zero. A -1 value indicates GetMessage failed.
			if callErr == syscall.Errno(0) {
				callErr = syscall.GetLastError()
			}
			m.mu.Lock()
			m.loopErr = fmt.Errorf("receive global hotkey message: %w", callErr)
			m.mu.Unlock()
			return
		case 0:
			return
		default:
			if message.message == wmHotkey {
				action := Start
				if message.wParam == stopHotkeyID {
					action = Stop
				}
				go handler(action)
			}
		}
	}
}

func register(id uintptr, shortcut parsedShortcut) error {
	result, _, callErr := registerHotKeyProc.Call(0, id, uintptr(shortcut.modifiers|modNoRepeat), uintptr(shortcut.key))
	if result != 0 {
		return nil
	}
	if callErr == syscall.Errno(0) {
		callErr = syscall.GetLastError()
	}
	return fmt.Errorf("register global shortcut %s: %w (the shortcut may already be in use)", shortcut.canonical, callErr)
}

func unregister(id uintptr) error {
	result, _, callErr := unregisterHotKeyProc.Call(0, id)
	if result != 0 {
		return nil
	}
	if callErr == syscall.Errno(0) {
		callErr = syscall.GetLastError()
	}
	return fmt.Errorf("unregister global hotkey %d: %w", id, callErr)
}

func (m *systemManager) Close() error {
	m.mu.Lock()
	if !m.started {
		err := m.loopErr
		m.loopErr = nil
		m.mu.Unlock()
		return err
	}
	threadID, done := m.threadID, m.done
	m.mu.Unlock()
	if threadID != 0 {
		posted, _, callErr := postThreadMessageProc.Call(uintptr(threadID), wmQuit, 0, 0)
		if posted == 0 {
			if callErr == syscall.Errno(0) {
				callErr = syscall.GetLastError()
			}
			return fmt.Errorf("stop global hotkey message loop: %w", callErr)
		}
	}
	<-done
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.loopErr
	m.loopErr, m.done = nil, nil
	return err
}
