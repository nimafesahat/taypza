package app

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"voxtype/internal/asr"
	"voxtype/internal/audio"
	"voxtype/internal/dictation"
	"voxtype/internal/injection"
	"voxtype/internal/langselect"
)

type Service struct {
	opMu             sync.Mutex
	mu               sync.RWMutex
	session          *dictation.Session
	recorder         *audio.Recorder
	engine           asr.Engine
	modelConfig      asr.Config
	audioSink        audio.Sink
	injector         injection.Injector
	target           injection.Target
	hasTarget        bool
	stream           *asr.Stream
	inference        asr.StreamState
	inferenceErr     string
	detector         asr.LanguageDetector
	detectorLoaded   bool
	detectedLanguage string
	languageNotice   string
	lastAutoLanguage string

	insertionMu    sync.Mutex
	insertionQueue chan insertionJob
	insertionDone  chan struct{}
}

type insertionJob struct {
	target injection.Target
	text   string
	words  []string
}

type Status struct {
	State            audio.State     `json:"state"`
	Error            string          `json:"error,omitempty"`
	SampleRate       int             `json:"sampleRate"`
	Channels         int             `json:"channels"`
	InferenceState   asr.StreamState `json:"inferenceState"`
	InferenceError   string          `json:"inferenceError,omitempty"`
	Language         string          `json:"language"`
	DetectedLanguage string          `json:"detectedLanguage,omitempty"`
	LanguageNotice   string          `json:"languageNotice,omitempty"`
	Preview          string          `json:"preview"`
	Committed        string          `json:"committed"`
	Commits          int             `json:"commits"`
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
		detector:    asr.NewLanguageDetector(),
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
	detectedLanguage := s.detectedLanguage
	languageNotice := s.languageNotice
	stream := s.stream
	s.mu.RUnlock()
	if language != langselect.Auto {
		detectedLanguage = ""
		languageNotice = ""
	}
	if stream != nil {
		streamStatus := stream.Status()
		if streamStatus.Error != "" {
			inference, inferenceErr = streamStatus.State, streamStatus.Error
		} else if inferenceErr == "" {
			inference = streamStatus.State
		}
	}
	return Status{
		State:            audioStatus.State,
		Error:            audioStatus.Error,
		SampleRate:       audioStatus.SampleRate,
		Channels:         audioStatus.Channels,
		InferenceState:   inference,
		InferenceError:   inferenceErr,
		Language:         language,
		DetectedLanguage: detectedLanguage,
		LanguageNotice:   languageNotice,
		Preview:          dictationStatus.Preview,
		Committed:        dictationStatus.Committed,
		Commits:          dictationStatus.Commits,
	}
}

// SetLanguage changes the recognition language immediately. If dictation is
// active, only the ASR stream is restarted; microphone capture and the current
// dictation session remain active.
func (s *Service) SetLanguage(language string) error {
	mode := langselect.Normalize(language)
	if err := langselect.Validate(mode); err != nil {
		return err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	active := s.recorder.Status().State == audio.Recording
	s.mu.Lock()
	s.modelConfig.Language = mode
	s.detectedLanguage = ""
	s.languageNotice = ""
	oldStream := s.stream
	if active {
		s.stream = nil
	}
	config := s.modelConfig
	fallback := s.lastAutoLanguage
	s.mu.Unlock()

	if !active {
		return nil
	}
	if oldStream != nil {
		if err := oldStream.Stop(); err != nil && !errors.Is(err, asr.ErrStreamIdle) {
			s.setInference(asr.StreamError, err.Error())
			return fmt.Errorf("stop previous recognition stream: %w", err)
		}
	}

	config.AutoFallback = fallback
	languageNotice := s.configureLanguageDetector(&config)
	s.mu.Lock()
	s.languageNotice = languageNotice
	s.mu.Unlock()

	stream := asr.NewStream(s.engine, config, s.onRecognitionEvent, s.onInferenceError)
	if err := stream.Start(); err != nil {
		s.setInference(asr.StreamError, err.Error())
		return fmt.Errorf("start recognition stream with language %q: %w", mode, err)
	}
	s.mu.Lock()
	s.stream = stream
	s.mu.Unlock()
	s.setInference(asr.StreamReady, "")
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
	s.startInsertionWorker()
	s.mu.Lock()
	s.target, s.hasTarget = target, hasTarget
	config := s.modelConfig
	s.detectedLanguage = ""
	fallback := s.lastAutoLanguage
	s.mu.Unlock()
	config.AutoFallback = fallback
	languageNotice := s.configureLanguageDetector(&config)
	s.mu.Lock()
	s.languageNotice = languageNotice
	s.mu.Unlock()
	s.setInference(asr.StreamLoading, "")
	stream := asr.NewStream(s.engine, config, s.onRecognitionEvent, s.onInferenceError)
	if err := stream.Start(); err != nil {
		s.stopInsertionWorker()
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
		s.stopInsertionWorker()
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
	// The recognition stream has now delivered all final commits. Drain their
	// queued insertions before hiding/clearing the captured target.
	s.stopInsertionWorker()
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
	var err error
	if s.recorder.Status().State != audio.Idle || stream != nil {
		_, err = s.stopLocked()
	} else {
		s.stopInsertionWorker()
	}
	s.mu.Lock()
	detector := s.detector
	s.detectorLoaded = false
	s.mu.Unlock()
	if detector != nil {
		err = errors.Join(err, detector.Close())
	}
	return err
}

// configureLanguageDetector loads the optional native LID model once. It
// leaves dictation available when Auto detection cannot be initialized, but
// returns a user-visible notice instead of silently pretending detection ran.
func (s *Service) configureLanguageDetector(config *asr.Config) string {
	if langselect.Normalize(config.Language) != langselect.Auto {
		config.Detector = nil
		return ""
	}

	s.mu.RLock()
	detector, loaded := s.detector, s.detectorLoaded
	s.mu.RUnlock()
	if detector == nil {
		config.Detector = nil
		return "Automatic language detection is unavailable in this build; using the fallback language."
	}
	if !loaded {
		if err := detector.Load(config.LidModelPath, config.VADPath); err != nil {
			config.Detector = nil
			return fmt.Sprintf("Automatic language detection is unavailable: %v. Using the fallback language.", err)
		}
		s.mu.Lock()
		s.detectorLoaded = true
		s.mu.Unlock()
	}
	config.Detector = detector
	return ""
}

func (s *Service) onAudio(chunk audio.Chunk) {
	if s.audioSink != nil {
		s.audioSink(chunk)
	}
	s.mu.RLock()
	stream := s.stream
	s.mu.RUnlock()
	if stream != nil {
		if err := stream.Submit(chunk.Samples); err != nil && !errors.Is(err, asr.ErrStreamIdle) {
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
		text, wordChunks := formatCommitForInsertion(event, before.Committed != "")
		inserted, err := s.session.CommitExact(event.ID, text)
		if err != nil {
			s.onInferenceError(err)
			return
		}
		if !inserted || text == "" || s.injector == nil {
			return
		}
		s.mu.RLock()
		target, hasTarget := s.target, s.hasTarget
		s.mu.RUnlock()
		if !hasTarget {
			s.onInferenceError(errors.New("no focused text target was captured for committed speech"))
			return
		}
		job := insertionJob{target: target, text: text, words: append([]string(nil), wordChunks...)}
		if queued, queueAvailable := s.enqueueInsertion(job); queueAvailable {
			if !queued {
				s.onInferenceError(errors.New("text insertion queue is full; committed speech was not inserted"))
			}
			return
		}
		// Direct calls are retained for unit tests and integrations that invoke
		// onRecognitionEvent outside an active recording session.
		s.insertCommitted(job)
	case asr.Replace:
		s.onInferenceError(errors.New("TinyASR returned a full-context replacement; committed text was preserved"))
	case asr.Language:
		s.mu.Lock()
		if event.Confidence > 0 {
			s.detectedLanguage = event.Text
			s.lastAutoLanguage = event.Text
			s.languageNotice = ""
		} else {
			s.detectedLanguage = ""
			if langselect.Normalize(s.modelConfig.Language) == langselect.Auto && s.languageNotice == "" {
				used := "English"
				if event.Text == langselect.Persian {
					used = "Persian"
				}
				s.languageNotice = "No confident language result; using " + used + " for this dictation."
			}
		}
		s.mu.Unlock()
	}
}

// formatCommitForInsertion preserves TinyASR's word boundaries and join
// flags. The returned chunks concatenate to exactly the returned full text.
// They are finalized words only; unstable Partial events are never typed.
func formatCommitForInsertion(event asr.Event, hasPreviousText bool) (string, []string) {
	if len(event.Words) == 0 {
		if event.Text == "" {
			return "", nil
		}
		text := event.Text
		if hasPreviousText {
			text = " " + text
		}
		return text, splitProgressiveChunks(text)
	}

	var full strings.Builder
	chunks := make([]string, 0, len(event.Words))
	hasPreviousWord := hasPreviousText
	for _, word := range event.Words {
		if word.Text == "" {
			continue
		}
		chunk := word.Text
		if hasPreviousWord && !word.Join {
			chunk = " " + chunk
		}
		full.WriteString(chunk)

		// Join=true means this token belongs to the previous word (usually
		// punctuation or a script without spaces). Keep it in the same paste so
		// the progressive typer never inserts a visible pause before punctuation.
		if word.Join && len(chunks) > 0 {
			chunks[len(chunks)-1] += chunk
		} else {
			chunks = append(chunks, chunk)
		}
		hasPreviousWord = true
	}
	if len(chunks) == 0 && event.Text != "" {
		text := event.Text
		if hasPreviousText {
			text = " " + text
		}
		return text, splitProgressiveChunks(text)
	}
	return full.String(), chunks
}

// splitProgressiveChunks preserves every rune while dividing fallback ASR text
// into word-sized insertion units. This keeps the progressive effect even when
// the recognizer does not provide explicit word timestamps/boundaries.
func splitProgressiveChunks(text string) []string {
	var chunks []string
	var current strings.Builder
	var leadingSpace strings.Builder
	for _, r := range text {
		if unicode.IsSpace(r) {
			if current.Len() > 0 {
				current.WriteRune(r)
				chunks = append(chunks, current.String())
				current.Reset()
			} else {
				leadingSpace.WriteRune(r)
			}
			continue
		}
		if current.Len() == 0 && leadingSpace.Len() > 0 {
			current.WriteString(leadingSpace.String())
			leadingSpace.Reset()
		}
		current.WriteRune(r)
	}
	if current.Len() > 0 {
		chunks = append(chunks, current.String())
	}
	if leadingSpace.Len() > 0 {
		if len(chunks) > 0 {
			chunks[len(chunks)-1] += leadingSpace.String()
		} else {
			chunks = append(chunks, leadingSpace.String())
		}
	}
	return chunks
}

// startInsertionWorker starts one ordered consumer for final ASR commits. The
// ASR worker must never wait while clipboard/keyboard input is being delivered;
// otherwise word-by-word rendering could fill the bounded audio queue.
func (s *Service) startInsertionWorker() {
	s.insertionMu.Lock()
	defer s.insertionMu.Unlock()
	if s.insertionQueue != nil {
		return
	}
	queue := make(chan insertionJob, 128)
	done := make(chan struct{})
	s.insertionQueue, s.insertionDone = queue, done
	go func() {
		defer close(done)
		for job := range queue {
			s.insertCommitted(job)
		}
	}()
}

// enqueueInsertion returns (queued, available). A full queue is reported
// immediately instead of blocking audio recognition or silently dropping text.
func (s *Service) enqueueInsertion(job insertionJob) (queued bool, available bool) {
	s.insertionMu.Lock()
	defer s.insertionMu.Unlock()
	if s.insertionQueue == nil {
		return false, false
	}
	select {
	case s.insertionQueue <- job:
		return true, true
	default:
		return false, true
	}
}

// stopInsertionWorker closes the queue and waits for all already-committed text
// to finish inserting. It is called only after stream.Stop has drained ASR.
func (s *Service) stopInsertionWorker() {
	s.insertionMu.Lock()
	queue, done := s.insertionQueue, s.insertionDone
	if queue != nil {
		s.insertionQueue, s.insertionDone = nil, nil
		close(queue)
	}
	s.insertionMu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *Service) insertCommitted(job insertionJob) {
	if s.injector == nil || job.text == "" {
		return
	}
	var err error
	if wordInjector, ok := s.injector.(injection.WordwiseInjector); ok && len(job.words) > 0 {
		err = wordInjector.InsertWords(job.target, job.words)
	} else {
		err = s.injector.Insert(job.target, job.text)
	}
	if err != nil {
		s.onInferenceError(fmt.Errorf("insert committed text: %w", err))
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
