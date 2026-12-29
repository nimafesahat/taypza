package app

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"voxtype/internal/asr"
	"voxtype/internal/audio"
	"voxtype/internal/dictation"
	"voxtype/internal/injection"
)

type Service struct {
	opMu         sync.Mutex
	mu           sync.RWMutex
	session      *dictation.Session
	recorder     *audio.Recorder
	engine       asr.Engine
	modelConfig  asr.Config
	audioSink    audio.Sink
	injector     injection.Injector
	target       injection.Target
	hasTarget    bool
	stream       *asr.Stream
	inference    asr.StreamState
	inferenceErr string
}

type Status struct {
	State          audio.State     `json:"state"`
	Error          string          `json:"error,omitempty"`
	SampleRate     int             `json:"sampleRate"`
	Channels       int             `json:"channels"`
	InferenceState asr.StreamState `json:"inferenceState"`
	InferenceError string          `json:"inferenceError,omitempty"`
	Language       string          `json:"language"`
	Preview        string          `json:"preview"`
	Committed      string          `json:"committed"`
	Commits        int             `json:"commits"`
}

func NewService() *Service {
	return NewServiceWithInjector(audio.NewSystemSource(), nil, asr.NewEngine(), asr.DefaultConfig(), injection.NewSystemInjector())
}

func NewServiceWithAudioSource(source audio.Source, sink audio.Sink) *Service {
	return NewServiceWithComponents(source, sink, asr.NewEngine(), asr.DefaultConfig())
}

func NewServiceWithComponents(source audio.Source, sink audio.Sink, engine asr.Engine, modelConfig asr.Config) *Service {
	return NewServiceWithInjector(source, sink, engine, modelConfig, nil)
}

func NewServiceWithInjector(source audio.Source, sink audio.Sink, engine asr.Engine, modelConfig asr.Config, injector injection.Injector) *Service {
	s := &Service{
		session:     dictation.New(),
		engine:      engine,
		modelConfig: modelConfig,
		audioSink:   sink,
		injector:    injector,
		inference:   asr.StreamIdle,
	}
	s.recorder = audio.NewRecorder(source, s.onAudio)
	return s
}

func (s *Service) Status() Status {
	audioStatus := s.recorder.Status()
	dictationStatus := s.session.Snapshot()
	s.mu.RLock()
	inference, inferenceErr := s.inference, s.inferenceErr
	language := s.modelConfig.Language
	stream := s.stream
	s.mu.RUnlock()
	if stream != nil {
		streamStatus := stream.Status()
		if streamStatus.Error != "" {
			inference, inferenceErr = streamStatus.State, streamStatus.Error
		} else if inferenceErr == "" {
			inference = streamStatus.State
		}
	}
	return Status{
		State:          audioStatus.State,
		Error:          audioStatus.Error,
		SampleRate:     audioStatus.SampleRate,
		Channels:       audioStatus.Channels,
		InferenceState: inference,
		InferenceError: inferenceErr,
		Language:       language,
		Preview:        dictationStatus.Preview,
		Committed:      dictationStatus.Committed,
		Commits:        dictationStatus.Commits,
	}
}

// SetLanguage selects one language code for the next streaming session.
func (s *Service) SetLanguage(language string) error {
	language = strings.TrimSpace(language)
	if language == "" || strings.ContainsAny(language, ",; |+") {
		return errors.New("select exactly one TinyASR language")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.recorder.Status().State != audio.Idle {
		return errors.New("language can only be changed while microphone capture is idle")
	}
	s.mu.Lock()
	s.modelConfig.Language = language
	s.mu.Unlock()
	return nil
}

func (s *Service) Start() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	var target injection.Target
	hasTarget := false
	if s.injector != nil {
		var err error
		target, err = s.injector.CaptureTarget()
		if err != nil {
			s.setInference(asr.StreamError, err.Error())
			return fmt.Errorf("capture text insertion target: %w", err)
		}
		hasTarget = true
	}
	if err := s.session.Start(); err != nil {
		return err
	}
	s.mu.Lock()
	s.target, s.hasTarget = target, hasTarget
	s.mu.Unlock()
	s.setInference(asr.StreamLoading, "")
	stream := asr.NewStream(s.engine, s.modelConfig, s.onRecognitionEvent, s.onInferenceError)
	if err := stream.Start(); err != nil {
		_, _ = s.session.Stop()
		s.clearTarget()
		s.setInference(asr.StreamError, err.Error())
		return err
	}
	s.mu.Lock()
	s.stream = stream
	s.mu.Unlock()
	if err := s.recorder.Start(); err != nil {
		_ = stream.Stop()
		s.mu.Lock()
		s.stream = nil
		s.mu.Unlock()
		s.clearTarget()
		_, _ = s.session.Stop()
		s.setInference(asr.StreamError, err.Error())
		return err
	}
	s.setInference(asr.StreamReady, "")
	return nil
}

func (s *Service) Stop() (Status, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stopLocked()
}

func (s *Service) stopLocked() (Status, error) {
	var stopErrors []error
	if err := s.recorder.Stop(); err != nil {
		stopErrors = append(stopErrors, err)
	}
	s.mu.RLock()
	stream := s.stream
	s.mu.RUnlock()
	if stream != nil {
		if err := stream.Stop(); err != nil {
			stopErrors = append(stopErrors, err)
		}
	}
	if s.session.Snapshot().State == dictation.Recording {
		if _, sessionErr := s.session.Stop(); sessionErr != nil {
			stopErrors = append(stopErrors, sessionErr)
		}
	}
	s.mu.Lock()
	s.stream = nil
	s.target, s.hasTarget = injection.Target{}, false
	switch {
	case len(stopErrors) > 0:
		if s.inferenceErr != "" {
			stopErrors = append(stopErrors, errors.New(s.inferenceErr))
		}
		s.inference, s.inferenceErr = asr.StreamError, errors.Join(stopErrors...).Error()
	case s.inferenceErr != "":
		s.inference = asr.StreamError
	default:
		s.inference, s.inferenceErr = asr.StreamIdle, ""
	}
	s.mu.Unlock()
	return s.Status(), errors.Join(stopErrors...)
}

// ServiceShutdown is called by Wails v3 before service teardown. It closes the
// capture device and TinyASR session through the same ordered stop path.
func (s *Service) ServiceShutdown() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.RLock()
	stream := s.stream
	s.mu.RUnlock()
	if s.recorder.Status().State == audio.Idle && stream == nil {
		return nil
	}
	_, err := s.stopLocked()
	return err
}

func (s *Service) onAudio(chunk audio.Chunk) {
	if s.audioSink != nil {
		s.audioSink(chunk)
	}
	s.mu.RLock()
	stream := s.stream
	s.mu.RUnlock()
	if stream != nil {
		if err := stream.Submit(chunk.Samples); err != nil {
			s.onInferenceError(err)
		}
	}
}

func (s *Service) onRecognitionEvent(event asr.Event) {
	switch event.Kind {
	case asr.Partial:
		_ = s.session.Preview(event.Text)
	case asr.Commit:
		before := s.session.Snapshot()
		inserted, err := s.session.Commit(event.ID, event.Text)
		if err != nil {
			s.onInferenceError(err)
			return
		}
		if !inserted || event.Text == "" || s.injector == nil {
			return
		}
		s.mu.RLock()
		target, hasTarget := s.target, s.hasTarget
		s.mu.RUnlock()
		if !hasTarget {
			s.onInferenceError(errors.New("no focused text target was captured for committed speech"))
			return
		}
		text := event.Text
		if before.Committed != "" {
			text = " " + text
		}
		if err := s.injector.Insert(target, text); err != nil {
			s.onInferenceError(fmt.Errorf("insert committed text: %w", err))
		}
	case asr.Replace:
		s.onInferenceError(errors.New("TinyASR returned a full-context replacement; committed text was preserved"))
	}
}

func (s *Service) clearTarget() {
	s.mu.Lock()
	s.target, s.hasTarget = injection.Target{}, false
	s.mu.Unlock()
}

func (s *Service) onInferenceError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.inference, s.inferenceErr = asr.StreamError, err.Error()
	s.mu.Unlock()
}

func (s *Service) setInference(state asr.StreamState, err string) {
	s.mu.Lock()
	s.inference, s.inferenceErr = state, err
	s.mu.Unlock()
}
