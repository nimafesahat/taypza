package asr

import "errors"

type EventKind string

const (
	Partial        EventKind = "partial"
	Commit         EventKind = "commit"
	Replace        EventKind = "replace"
	EndOfUtterance EventKind = "eou"
)

type Event struct {
	Kind EventKind `json:"type"`
	Text string    `json:"text,omitempty"`
	ID   uint64    `json:"id,omitempty"`
}

type Engine interface {
	Load(modelPath, vadPath string, language string) error
	Push([]float32) ([]Event, error)
	Finish() ([]Event, error)
	Close() error
}

var ErrUnavailable = errors.New("TinyASR native library is not built; see docs/native-build.md")
