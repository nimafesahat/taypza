package asr

import "errors"

type EventKind string

const (
	Partial        EventKind = "partial"
	Commit         EventKind = "commit"
	Replace        EventKind = "replace"
	EndOfUtterance EventKind = "eou"
	// Language reports the language selected for an Auto-mode session.
	Language EventKind = "language"
)

// Word is a stable, finalized word from TinyASR. Join means this word is
// concatenated directly to the previous word (typically punctuation or a
// language-specific no-space boundary).
type Word struct {
	Text  string  `json:"text"`
	Join  bool    `json:"join,omitempty"`
	Start float64 `json:"start,omitempty"`
	End   float64 `json:"end,omitempty"`
}

type Event struct {
	Kind       EventKind `json:"type"`
	Text       string    `json:"text,omitempty"`
	Words      []Word    `json:"words,omitempty"`
	ID         uint64    `json:"id,omitempty"`
	Confidence float32   `json:"confidence,omitempty"`
}

type Engine interface {
	Load(modelPath, vadPath string, language string) error
	Push([]float32) ([]Event, error)
	Finish() ([]Event, error)
	Close() error
}

var ErrUnavailable = errors.New("TinyASR native library is not built; see docs/native-build.md")
