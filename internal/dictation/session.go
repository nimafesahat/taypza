package dictation

import (
	"errors"
	"sync"
)

var ErrNotRecording = errors.New("dictation is not recording")
var ErrAlreadyRecording = errors.New("dictation is already recording")

type State string

const (
	Idle      State = "idle"
	Recording State = "recording"
)

type Snapshot struct {
	State     State  `json:"state"`
	Preview   string `json:"preview"`
	Committed string `json:"committed"`
	Commits   int    `json:"commits"`
}

// Session only appends final segments. Preview hypotheses are UI state and can
// never mutate already committed text or text in another application.
type Session struct {
	mu        sync.Mutex
	state     State
	preview   string
	committed string
	seen      map[uint64]struct{}
}

func New() *Session { return &Session{state: Idle, seen: make(map[uint64]struct{})} }

func (s *Session) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Recording {
		return ErrAlreadyRecording
	}
	s.state, s.preview, s.committed, s.seen = Recording, "", "", make(map[uint64]struct{})
	return nil
}

func (s *Session) Preview(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != Recording {
		return ErrNotRecording
	}
	s.preview = text
	return nil
}

// Commit consumes a monotonically unique segment ID provided by the recognizer.
// A repeated event is ignored, and committed text is append-only.
func (s *Session) Commit(id uint64, text string) (bool, error) {
	return s.commit(id, text, true)
}

// CommitExact appends text exactly as formatted by the recognizer adapter.
// This preserves punctuation joins and line breaks across word-level events.
func (s *Session) CommitExact(id uint64, text string) (bool, error) {
	return s.commit(id, text, false)
}

func (s *Session) commit(id uint64, text string, separate bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != Recording {
		return false, ErrNotRecording
	}
	if _, ok := s.seen[id]; ok {
		return false, nil
	}
	s.seen[id] = struct{}{}
	if text != "" {
		if separate && s.committed != "" {
			s.committed += " "
		}
		s.committed += text
	}
	s.preview = ""
	return true, nil
}

func (s *Session) Stop() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != Recording {
		return Snapshot{}, ErrNotRecording
	}
	s.state, s.preview = Idle, ""
	return s.snapshot(), nil
}

func (s *Session) Snapshot() Snapshot { s.mu.Lock(); defer s.mu.Unlock(); return s.snapshot() }
func (s *Session) snapshot() Snapshot {
	return Snapshot{State: s.state, Preview: s.preview, Committed: s.committed, Commits: len(s.seen)}
}
