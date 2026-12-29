package asr

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"voxtype/internal/langselect"
)

const (
	streamQueueDepth = 64 // 1.28 seconds of 20 ms frames.
	maxAudioChunk    = 320
)

var (
	ErrStreamActive = errors.New("recognition stream is already active")
	ErrStreamIdle   = errors.New("recognition stream is not active")
	ErrAudioQueue   = errors.New("recognition audio queue is full")
)

type StreamState string

const (
	StreamIdle     StreamState = "idle"
	StreamLoading  StreamState = "loading"
	StreamReady    StreamState = "ready"
	StreamStopping StreamState = "stopping"
	StreamError    StreamState = "error"
)

type StreamStatus struct {
	State StreamState
	Error string
}

// Stream serializes all Engine calls on a worker and places a fixed upper
// bound on queued audio. Submit copies the callback-owned audio before return.
type Stream struct {
	mu      sync.Mutex
	engine  Engine
	config  Config
	onEvent func(Event)
	onError func(error)
	state   StreamState
	errText string
	queue   chan []float32
	done    chan struct{}
	failure error
}

func NewStream(engine Engine, config Config, onEvent func(Event), onError func(error)) *Stream {
	return &Stream{engine: engine, config: config, onEvent: onEvent, onError: onError, state: StreamIdle}
}

func (s *Stream) Status() StreamStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return StreamStatus{State: s.state, Error: s.errText}
}

func (s *Stream) Start() error {
	s.mu.Lock()
	if s.state == StreamLoading || s.state == StreamReady || s.state == StreamStopping {
		s.mu.Unlock()
		return ErrStreamActive
	}
	s.state, s.errText, s.failure = StreamLoading, "", nil
	s.mu.Unlock()
	if s.engine == nil {
		return s.setError(ErrUnavailable)
	}

	auto := langselect.Normalize(s.config.Language) == langselect.Auto
	var selector *langselect.Selector
	if auto {
		if s.config.Detector == nil {
			// No detector is available (for example a build without the native
			// library or a missing tinylid file). Use the fallback immediately
			// so dictation still works.
			fallback := langselect.ForceDecision(s.config.AutoFallback)
			if err := s.engine.Load(s.config.ModelPath, s.config.VADPath, fallback.Language); err != nil {
				return s.setError(fmt.Errorf("load TinyASR model: %w", err))
			}
			s.emit([]Event{{Kind: Language, Text: fallback.Language}})
		} else {
			selector = langselect.NewSelector(langselect.Options{
				Detector: s.config.Detector,
				Fallback: s.config.AutoFallback,
			})
		}
	} else {
		language := langselect.Normalize(s.config.Language)
		if err := s.engine.Load(s.config.ModelPath, s.config.VADPath, language); err != nil {
			return s.setError(fmt.Errorf("load TinyASR model: %w", err))
		}
	}

	s.mu.Lock()
	s.queue = make(chan []float32, streamQueueDepth)
	s.done = make(chan struct{})
	s.state = StreamReady
	queue, done := s.queue, s.done
	s.mu.Unlock()
	go s.run(queue, done, selector)
	return nil
}

func (s *Stream) Submit(samples []float32) error {
	if len(samples) == 0 || len(samples) > maxAudioChunk {
		return fmt.Errorf("invalid TinyASR audio chunk length %d (want 1..%d)", len(samples), maxAudioChunk)
	}
	for i, sample := range samples {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) || sample < -1 || sample > 1 {
			return fmt.Errorf("invalid TinyASR sample at index %d: must be finite and in [-1, 1]", i)
		}
	}
	copyOfSamples := append([]float32(nil), samples...)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StreamReady {
		if s.failure != nil {
			return s.failure
		}
		return ErrStreamIdle
	}
	select {
	case s.queue <- copyOfSamples:
		return nil
	default:
		return s.setErrorLocked(ErrAudioQueue)
	}
}

func (s *Stream) Stop() error {
	s.mu.Lock()
	if s.state == StreamIdle {
		s.mu.Unlock()
		return ErrStreamIdle
	}
	if s.state == StreamError && s.queue == nil {
		failure := s.failure
		s.mu.Unlock()
		return failure
	}
	if s.state == StreamStopping {
		done := s.done
		s.mu.Unlock()
		<-done
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.failure
	}
	s.state = StreamStopping
	queue, done := s.queue, s.done
	close(queue)
	s.mu.Unlock()
	<-done
	s.mu.Lock()
	defer s.mu.Unlock()
	failure := s.failure
	s.queue, s.done = nil, nil
	if s.failure != nil {
		s.state = StreamError
		return failure
	}
	s.state = StreamIdle
	s.errText = ""
	return nil
}

func (s *Stream) run(queue <-chan []float32, done chan<- struct{}, selector *langselect.Selector) {
	defer close(done)
	// Queue saturation is recorded as a stream error so callers are told that
	// the newest chunk was rejected. It must not cause already accepted chunks
	// to be thrown away: drain those chunks and finish the native session.
	var inferenceFailed bool
	loaded := selector == nil

	// startWithDecision loads the recognizer once the language is known and
	// replays every buffered sample in order so no speech is lost.
	startWithDecision := func(decision langselect.Decision) bool {
		if loaded {
			return true
		}
		if err := s.engine.Load(s.config.ModelPath, s.config.VADPath, decision.Language); err != nil {
			s.notifyError(fmt.Errorf("load TinyASR model: %w", err))
			inferenceFailed = true
			return false
		}
		loaded = true
		s.emit([]Event{{Kind: Language, Text: decision.Language, Confidence: decision.Confidence}})
		for offset := 0; offset < len(decision.Audio); offset += maxAudioChunk {
			end := min(offset+maxAudioChunk, len(decision.Audio))
			events, err := s.engine.Push(decision.Audio[offset:end])
			if err != nil {
				s.notifyError(fmt.Errorf("TinyASR inference: %w", err))
				inferenceFailed = true
				return false
			}
			s.emit(events)
		}
		return true
	}

	for samples := range queue {
		if inferenceFailed {
			continue
		}
		if selector != nil && !selector.Decided() {
			decision, decided := selector.Push(samples)
			if !decided {
				continue
			}
			startWithDecision(decision)
			continue
		}
		events, err := s.engine.Push(samples)
		if err != nil {
			s.notifyError(fmt.Errorf("TinyASR inference: %w", err))
			inferenceFailed = true
			continue
		}
		s.emit(events)
	}

	if selector != nil && !selector.Decided() && !inferenceFailed {
		decision, _ := selector.Finish()
		startWithDecision(decision)
	}
	if !inferenceFailed && loaded {
		events, err := s.engine.Finish()
		if err != nil {
			s.notifyError(fmt.Errorf("finish TinyASR session: %w", err))
		} else {
			s.emit(events)
		}
	}
	if err := s.engine.Close(); err != nil {
		s.notifyError(fmt.Errorf("close TinyASR session: %w", err))
	}
}

func (s *Stream) emit(events []Event) {
	for _, event := range events {
		if s.onEvent != nil {
			s.onEvent(event)
		}
	}
}

func (s *Stream) notifyError(err error) {
	s.mu.Lock()
	if s.failure == nil {
		s.setErrorLocked(err)
		if s.onError != nil {
			go s.onError(err)
		}
	}
	s.mu.Unlock()
}

func (s *Stream) setError(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setErrorLocked(err)
}

func (s *Stream) setErrorLocked(err error) error {
	s.state, s.errText, s.failure = StreamError, err.Error(), err
	if s.onError != nil {
		go s.onError(err)
	}
	return err
}
