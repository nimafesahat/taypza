//go:build windows

package injection

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	inputKeyboard   = 1
	keyEventUnicode = 0x0004
	keyEventKeyUp   = 0x0002

	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	wmChar        = 0x0102

	// Retained for the single-commit SendInput fallback. Word-wise insertion
	// uses the same safe 10 ms cadence, but sends one Unicode rune at a time.
	sendInputFallbackChunk = 1
	sendInputFallbackGap   = 10 * time.Millisecond
	// Time for the target application to consume the clipboard after Ctrl+V
	// before the original clipboard is restored.
	clipboardPasteDrain = 200 * time.Millisecond
	// Progressive input is sent in small batches rather than one syscall and
	// one timer wait per character. This keeps the UI responsive while avoiding
	// both a visible word-by-word crawl and an instant whole-sentence paste.
	progressiveBatchRunes = 4
	progressiveBatchGap   = 8 * time.Millisecond
	smoothCharacterGap    = 3 * time.Millisecond // compatibility fallback only
	smoothWordGap         = 0
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	getForegroundWindowProc = user32.NewProc("GetForegroundWindow")
	isWindowProc            = user32.NewProc("IsWindow")
	sendInputProc           = user32.NewProc("SendInput")
	getWindowThreadProc     = user32.NewProc("GetWindowThreadProcessId")
	getGUIThreadInfoProc    = user32.NewProc("GetGUIThreadInfo")
	getAncestorProc         = user32.NewProc("GetAncestor")
	postMessageProc         = user32.NewProc("PostMessageW")
	openClipboardProc       = user32.NewProc("OpenClipboard")
	closeClipboardProc      = user32.NewProc("CloseClipboard")
	emptyClipboardProc      = user32.NewProc("EmptyClipboard")
	enumClipboardFormats    = user32.NewProc("EnumClipboardFormats")
	getClipboardDataProc    = user32.NewProc("GetClipboardData")
	setClipboardDataProc    = user32.NewProc("SetClipboardData")
	globalAllocProc         = kernel32.NewProc("GlobalAlloc")
	globalLockProc          = kernel32.NewProc("GlobalLock")
	globalUnlockProc        = kernel32.NewProc("GlobalUnlock")
	globalSizeProc          = kernel32.NewProc("GlobalSize")
	globalFreeProc          = kernel32.NewProc("GlobalFree")
)

type systemInjector struct {
	mu         sync.Mutex
	insertMu   sync.Mutex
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

type rect struct {
	left, top, right, bottom int32
}

type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       rect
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
	i.insertMu.Lock()
	defer i.insertMu.Unlock()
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
	if err := checkForeground(hwnd); err != nil {
		return err
	}
	units := unicodeUnits(text)
	if len(units) == 0 {
		return nil
	}

	// Fast path: paste plain Unicode text through the clipboard, restoring the
	// previous clipboard contents before returning. This is one operation for
	// any length, works in Notepad, Chrome, and VS Code, and avoids the
	// RichEdit burst corruption of Unicode SendInput events.
	if inserted, err := i.insertViaClipboard(hwnd, units); err == nil && inserted {
		return nil
	} else if errors.Is(err, ErrFocusChanged) {
		return err
	}

	// Second path: post WM_CHAR messages directly to the focused control. It is
	// fast, keeps Unicode order, and needs no clipboard. Standard Win32,
	// Chromium, and Electron text controls process it.
	if err := insertViaMessages(hwnd, units); err == nil {
		return nil
	} else if errors.Is(err, ErrFocusChanged) {
		return err
	}

	// Final fallback: Unicode SendInput with the proven safe Notepad pacing.
	return insertViaSendInput(hwnd, units)
}

// InsertWords types only finalized words as paced Unicode keyboard input. It
// uses a character cadence plus a brief inter-word pause to create a natural
// progressive effect. If the target rejects synthetic input before any rune
// is accepted, it falls back to word-wise clipboard paste, then WM_CHAR.
func (i *systemInjector) InsertWords(target Target, words []string) error {
	i.insertMu.Lock()
	defer i.insertMu.Unlock()

	parts := make([]string, 0, len(words))
	for _, word := range words {
		if word != "" {
			parts = append(parts, word)
		}
	}
	if len(parts) == 0 {
		return nil
	}

	hwnd, err := strconv.ParseUint(target.NativeID, 16, 64)
	if err != nil || hwnd == 0 {
		return errors.New("invalid Windows insertion target")
	}
	i.mu.Lock()
	validGeneration := target.Generation != 0 && target.Generation == i.currentGen && uintptr(hwnd) == i.currentID
	i.mu.Unlock()
	if !validGeneration {
		return ErrFocusChanged
	}
	if err := checkForeground(hwnd); err != nil {
		return err
	}

	// Prefer character-wise Unicode input: unlike clipboard paste, this gives
	// the destination editor the same kind of per-character input stream as
	// ordinary typing. It does not touch the user's clipboard.
	inserted, typeErr := i.insertWordsViaSendInput(hwnd, parts)
	if inserted || errors.Is(typeErr, ErrFocusChanged) {
		return typeErr
	}
	if typeErr == nil {
		return nil
	}

	// Some applications block synthetic Unicode keyboard input. If nothing was
	// inserted, retry using one clipboard transaction with word-wise pastes.
	// This path snapshots and restores the user's original clipboard. Never
	// retry after a partial SendInput because that would duplicate the prefix.
	inserted, pasteErr := i.insertWordsViaClipboard(hwnd, parts)
	if inserted || errors.Is(pasteErr, ErrFocusChanged) {
		return pasteErr
	}
	if pasteErr == nil {
		return nil
	}

	// Final compatibility path for controls that accept focused WM_CHAR but
	// reject both SendInput and clipboard paste. It is safe only before any
	// text has been inserted.
	for index, part := range parts {
		if err := insertViaMessages(hwnd, unicodeUnits(part)); err != nil {
			return err
		}
		if index < len(parts)-1 {
			time.Sleep(smoothWordGap)
		}
	}
	return nil
}

// insertWordsViaSendInput renders each finalized rune as Unicode keyboard
// input with a short, fixed cadence. It checks the foreground owner repeatedly
// so input is never redirected if the user switches applications mid-dictation.
// The bool reports whether any input event was accepted; callers must not retry
// another insertion method after a partial write.
func (i *systemInjector) insertWordsViaSendInput(hwnd uint64, words []string) (inserted bool, resultErr error) {
	// Join the finalized word chunks first. The chunks already contain the
	// correct spaces and punctuation; typing across chunk boundaries prevents
	// an artificial pause after every ASR word.
	var text strings.Builder
	for _, word := range words {
		text.WriteString(word)
	}
	runes := []rune(text.String())
	if len(runes) == 0 {
		return false, nil
	}

	// Send several Unicode characters in each SendInput call. The previous
	// implementation made a syscall, checked foreground focus, and slept for
	// every rune, then added another sleep between every word. That compounded
	// into the sluggish, uneven effect reported by the user. Small batches keep
	// visible progressive typing without the per-character overhead.
	for offset := 0; offset < len(runes); offset += progressiveBatchRunes {
		if err := checkForeground(hwnd); err != nil {
			return inserted, err
		}
		limit := offset + progressiveBatchRunes
		if limit > len(runes) {
			limit = len(runes)
		}

		var inputs [16]nativeInput // 4 runes; surrogate pairs need 4 events each
		count := 0
		for _, character := range runes[offset:limit] {
			units := unicodeUnits(string(character))
			if character == '\n' {
				units = []uint16{'\r'}
			}
			for _, unit := range units {
				down := nativeInput{}
				down.typeID = inputKeyboard
				key := (*keyboardInput)(unsafe.Pointer(&down.data))
				key.scan = unit
				key.flags = keyEventUnicode
				up := down
				(*keyboardInput)(unsafe.Pointer(&up.data)).flags = keyEventUnicode | keyEventKeyUp
				inputs[count], inputs[count+1] = down, up
				count += 2
			}
		}
		if count == 0 {
			continue
		}

		sent, _, callErr := sendInputProc.Call(
			uintptr(count),
			uintptr(unsafe.Pointer(&inputs[0])),
			unsafe.Sizeof(inputs[0]),
		)
		runtime.KeepAlive(inputs)
		if sent > 0 {
			inserted = true
		}
		if sent != uintptr(count) {
			if callErr == syscall.Errno(0) {
				callErr = errors.New("Windows blocked or partially accepted Unicode keyboard input")
			}
			return inserted, fmt.Errorf("type progressive Unicode batch: sent %d of %d keyboard events: %w", sent, count, callErr)
		}
		if limit < len(runes) {
			time.Sleep(progressiveBatchGap)
		}
	}
	return inserted, nil
}

func (i *systemInjector) insertWordsViaClipboard(hwnd uint64, words []string) (inserted bool, resultErr error) {
	snapshot := readClipboardSnapshot()
	if snapshot.unsupported {
		return false, errors.New("clipboard contents cannot be preserved safely")
	}
	defer func() {
		if inserted {
			time.Sleep(clipboardPasteDrain)
		}
		restoreClipboard(snapshot)
	}()

	for index, word := range words {
		if err := checkForeground(hwnd); err != nil {
			return inserted, err
		}
		if err := writeClipboardText(unicodeUnits(word)); err != nil {
			return inserted, err
		}
		time.Sleep(15 * time.Millisecond)
		if err := checkForeground(hwnd); err != nil {
			return inserted, err
		}
		if err := sendClipboardPasteShortcut(); err != nil {
			// SendInput may have accepted a prefix of the shortcut, so treat this
			// as an attempted insertion and never retry the same words elsewhere.
			return true, err
		}
		inserted = true
		if index < len(words)-1 {
			time.Sleep(smoothWordGap)
		}
	}
	return inserted, nil
}

func sendClipboardPasteShortcut() error {
	var inputs [4]nativeInput
	keys := []struct {
		vk uint16
		up bool
	}{{0x11, false}, {0x56, false}, {0x56, true}, {0x11, true}}
	for index, key := range keys {
		inputs[index] = nativeInput{}
		inputs[index].typeID = inputKeyboard
		ki := (*keyboardInput)(unsafe.Pointer(&inputs[index].data))
		ki.virtualKey = key.vk
		if key.up {
			ki.flags = keyEventKeyUp
		}
	}
	sent, _, callErr := sendInputProc.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	runtime.KeepAlive(inputs)
	if sent != uintptr(len(inputs)) {
		if callErr == syscall.Errno(0) {
			callErr = errors.New("Windows may have blocked Ctrl+V")
		}
		return fmt.Errorf("send clipboard paste shortcut: %w", callErr)
	}
	return nil
}

func checkForeground(hwnd uint64) error {
	foreground, _, _ := getForegroundWindowProc.Call()
	isWindow, _, _ := isWindowProc.Call(uintptr(hwnd))
	if isWindow == 0 || foreground != uintptr(hwnd) {
		return ErrFocusChanged
	}
	return nil
}

type clipboardFormat struct {
	format uint32
	data   []byte
}

type clipboardSnapshot struct {
	formats     []clipboardFormat
	unsupported bool
}

func openClipboardWithRetry() error {
	var lastErr error
	for attempt := 0; attempt < 8; attempt++ {
		opened, _, callErr := openClipboardProc.Call(0)
		if opened != 0 {
			return nil
		}
		lastErr = callErr
		time.Sleep(5 * time.Millisecond)
	}
	if lastErr == nil || lastErr == syscall.Errno(0) {
		lastErr = errors.New("clipboard is busy")
	}
	return fmt.Errorf("open clipboard: %w", lastErr)
}

// saveableClipboardFormat reports whether the format handle is HGLOBAL-based
// and can be copied safely. GDI/ENHMETAFILE handles are rejected so we never
// destroy or corrupt an image clipboard when restoring it.
func saveableClipboardFormat(format uint32) bool {
	switch format {
	case 2, 3, 9, 14: // CF_BITMAP, CF_METAFILEPICT, CF_PALETTE, CF_ENHMETAFILE
		return false
	default:
		return true
	}
}

func readClipboardSnapshot() clipboardSnapshot {
	snapshot := clipboardSnapshot{}
	if err := openClipboardWithRetry(); err != nil {
		snapshot.unsupported = true
		return snapshot
	}
	defer closeClipboardProc.Call()
	var format uintptr
	for {
		next, _, _ := enumClipboardFormats.Call(format)
		if next == 0 {
			break
		}
		format = next
		if !saveableClipboardFormat(uint32(format)) {
			snapshot.unsupported = true
			return snapshot
		}
		handle, _, _ := getClipboardDataProc.Call(format)
		if handle == 0 {
			snapshot.unsupported = true
			return snapshot
		}
		size, _, _ := globalSizeProc.Call(handle)
		if size == 0 {
			snapshot.formats = append(snapshot.formats, clipboardFormat{format: uint32(format), data: []byte{}})
			continue
		}
		ptr, _, _ := globalLockProc.Call(handle)
		if ptr == 0 {
			snapshot.unsupported = true
			return snapshot
		}
		data := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(size))...)
		globalUnlockProc.Call(handle)
		snapshot.formats = append(snapshot.formats, clipboardFormat{format: uint32(format), data: data})
	}
	return snapshot
}

func writeClipboardText(units []uint16) error {
	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer closeClipboardProc.Call()
	if opened, _, _ := emptyClipboardProc.Call(); opened == 0 {
		return errors.New("empty clipboard")
	}
	hMem, _, _ := globalAllocProc.Call(gmemMoveable, uintptr(len(units)+1)*2)
	if hMem == 0 {
		return errors.New("allocate clipboard memory")
	}
	ptr, _, _ := globalLockProc.Call(hMem)
	if ptr == 0 {
		globalFreeProc.Call(hMem)
		return errors.New("lock clipboard memory")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(units)+1)
	copy(dst, units)
	dst[len(units)] = 0
	globalUnlockProc.Call(hMem)
	if result, _, callErr := setClipboardDataProc.Call(cfUnicodeText, hMem); result == 0 {
		globalFreeProc.Call(hMem)
		if callErr == syscall.Errno(0) {
			callErr = errors.New("SetClipboardData failed")
		}
		return fmt.Errorf("set clipboard text: %w", callErr)
	}
	return nil
}

func restoreClipboard(snapshot clipboardSnapshot) {
	if snapshot.unsupported {
		return
	}
	if err := openClipboardWithRetry(); err != nil {
		return
	}
	defer closeClipboardProc.Call()
	if opened, _, _ := emptyClipboardProc.Call(); opened == 0 {
		return
	}
	for _, item := range snapshot.formats {
		size := len(item.data)
		if size == 0 {
			size = 1
		}
		hMem, _, _ := globalAllocProc.Call(gmemMoveable, uintptr(size))
		if hMem == 0 {
			continue
		}
		ptr, _, _ := globalLockProc.Call(hMem)
		if ptr == 0 {
			globalFreeProc.Call(hMem)
			continue
		}
		if len(item.data) > 0 {
			copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(item.data)), item.data)
		}
		globalUnlockProc.Call(hMem)
		if result, _, _ := setClipboardDataProc.Call(uintptr(item.format), hMem); result == 0 {
			globalFreeProc.Call(hMem)
		}
	}
}

func (i *systemInjector) insertViaClipboard(hwnd uint64, units []uint16) (bool, error) {
	snapshot := readClipboardSnapshot()
	if snapshot.unsupported {
		return false, errors.New("clipboard contents cannot be preserved safely")
	}
	if err := checkForeground(hwnd); err != nil {
		return false, err
	}
	if err := writeClipboardText(units); err != nil {
		restoreClipboard(snapshot)
		return false, err
	}
	// Give the clipboard update a moment to settle before the paste shortcut.
	time.Sleep(25 * time.Millisecond)
	restored := false
	defer func() {
		if !restored {
			restoreClipboard(snapshot)
		}
	}()
	if err := checkForeground(hwnd); err != nil {
		return false, err
	}
	if err := sendClipboardPasteShortcut(); err != nil {
		// The shortcut may have been partially accepted; signal an attempted
		// insertion so callers never type the same text a second time.
		return true, err
	}
	// Ctrl+V is processed asynchronously by the target. Wait for it to read
	// the clipboard before putting the previous contents back.
	time.Sleep(clipboardPasteDrain)
	restoreClipboard(snapshot)
	restored = true
	return true, nil
}

// focusedControl returns the focused child window of the foreground window.
// The root ancestor must match the captured target so focus changes cannot
// redirect messages into another application.
func focusedControl(hwnd uintptr) (uintptr, error) {
	var pid uint32
	thread, _, _ := getWindowThreadProc.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if thread == 0 {
		return 0, errors.New("foreground window has no input thread")
	}
	info := guiThreadInfo{cbSize: uint32(unsafe.Sizeof(guiThreadInfo{}))}
	ok, _, _ := getGUIThreadInfoProc.Call(thread, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.hwndFocus == 0 {
		return 0, errors.New("foreground window has no focused control")
	}
	root, _, _ := getAncestorProc.Call(info.hwndFocus, 2) // GA_ROOT
	if root != hwnd && info.hwndFocus != hwnd {
		return 0, ErrFocusChanged
	}
	return info.hwndFocus, nil
}

func insertViaMessages(hwnd uint64, units []uint16) error {
	if err := checkForeground(hwnd); err != nil {
		return err
	}
	focus, err := focusedControl(uintptr(hwnd))
	if err != nil {
		return err
	}
	for index, unit := range units {
		if index > 0 {
			if index%32 == 0 {
				if err := checkForeground(hwnd); err != nil {
					return err
				}
			}
			time.Sleep(smoothCharacterGap)
		}
		wParam := uintptr(unit)
		if unit == '\n' {
			// Standard edit controls accept CR as a line break through WM_CHAR.
			wParam = '\r'
		}
		result, _, callErr := postMessageProc.Call(focus, wmChar, wParam, 1)
		if result == 0 {
			if callErr == syscall.Errno(0) {
				callErr = errors.New("PostMessage failed")
			}
			return fmt.Errorf("post text character %d: %w", index, callErr)
		}
	}
	return nil
}

func insertViaSendInput(hwnd uint64, units []uint16) error {
	inputs := make([]nativeInput, sendInputFallbackChunk*2)
	for start := 0; start < len(units); start += sendInputFallbackChunk {
		if start > 0 {
			if err := checkForeground(hwnd); err != nil {
				return err
			}
		}
		end := min(start+sendInputFallbackChunk, len(units))
		count := 0
		for _, unit := range units[start:end] {
			down := nativeInput{}
			down.typeID = inputKeyboard
			(*keyboardInput)(unsafe.Pointer(&down.data)).scan = unit
			(*keyboardInput)(unsafe.Pointer(&down.data)).flags = keyEventUnicode
			up := down
			(*keyboardInput)(unsafe.Pointer(&up.data)).flags = keyEventUnicode | keyEventKeyUp
			inputs[count] = down
			inputs[count+1] = up
			count += 2
		}
		sent, _, callErr := sendInputProc.Call(
			uintptr(count),
			uintptr(unsafe.Pointer(&inputs[0])),
			unsafe.Sizeof(inputs[0]),
		)
		runtime.KeepAlive(inputs)
		if sent != uintptr(count) {
			if callErr == syscall.Errno(0) {
				callErr = errors.New("SendInput accepted fewer Unicode key events than requested; Windows may have blocked the request")
			}
			return fmt.Errorf("inject Unicode text: sent %d of %d keyboard events at character %d: %w", sent, count, start, callErr)
		}
		if end < len(units) {
			time.Sleep(sendInputFallbackGap)
		}
	}
	return nil
}
