package injection

import (
	"errors"
	"unicode/utf16"
)

var ErrFocusChanged = errors.New("focused application changed during dictation")

// Target identifies a focus generation, not just a window handle: the OS adapter
// must re-check it immediately before inserting to avoid sending text elsewhere.
type Target struct {
	NativeID   string
	Generation uint64
}
type Injector interface {
	CaptureTarget() (Target, error)
	Insert(Target, string) error
}

// WordwiseInjector is an optional extension for platforms that can render
// finalized speech one word at a time without exposing unstable ASR partials.
type WordwiseInjector interface {
	InsertWords(Target, []string) error
}

// unicodeUnits converts application text into the UTF-16 code units expected
// by Windows KEYEVENTF_UNICODE. The Windows backend sends key-down/key-up for
// each unit; keeping conversion platform-independent makes Persian and newline
// handling testable on every host.
func unicodeUnits(text string) []uint16 { return utf16.Encode([]rune(text)) }
