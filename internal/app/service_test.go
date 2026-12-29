package app

import (
	"errors"
	"strings"
	"testing"

	"voxtype/internal/asr"
	"voxtype/internal/audio"
	"voxtype/internal/injection"
	"voxtype/internal/langselect"
)

func TestStatusReturnsIdleSessionSnapshot(t *testing.T) {
	snapshot := NewService().Status()
	if snapshot.State != audio.Idle {
		t.Fatalf("Status state = %q, want %q", snapshot.State, audio.Idle)
	}
	if snapshot.Preview != "" || snapshot.Committed != "" || snapshot.Commits != 0 || snapshot.SampleRate != audio.SampleRate || snapshot.Channels != audio.Channels {
		t.Fatalf("Status returned unexpected initial data: %+v", snapshot)
	}
}

type testSource struct{ callbacks audio.Callbacks }

func (s *testSource) Start(_ audio.Config, callbacks audio.Callbacks) error {
	s.callbacks = callbacks
	return nil
}
func (s *testSource) Stop() error { return nil }

type testEngine struct {
	loadErr error
	loaded  []string
	nextID  uint64
}

func (e *testEngine) Load(_, _, language string) error {
	e.loaded = append(e.loaded, language)
	return e.loadErr
}
func (*testEngine) Push([]float32) ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Partial, Text: "temporary"}}, nil
}
func (e *testEngine) Finish() ([]asr.Event, error) {
	e.nextID++
	return []asr.Event{{Kind: asr.Commit, ID: e.nextID, Text: "final words"}}, nil
}
func (*testEngine) Close() error { return nil }

func TestServiceStartsAndStopsMicrophoneCapture(t *testing.T) {
	source := &testSource{}
	service := NewServiceWithComponents(source, nil, &testEngine{}, asr.Config{ModelPath: "m", VADPath: "v", Language: "en"})
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	source.callbacks.Chunk(audio.Chunk{SampleRate: audio.SampleRate, Samples: []float32{0.25}})
	if status := service.Status(); status.State != audio.Recording {
		t.Fatalf("status after Start = %+v", status)
	}
	status, err := service.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if status.State != audio.Idle {
		t.Fatalf("status after Stop = %+v", status)
	}
	if status.Committed != "final words" || status.Preview != "" {
		t.Fatalf("final text status = %+v", status)
	}
}

func TestAutoModeExposesUnavailableLanguageDetector(t *testing.T) {
	source := &testSource{}
	service := NewServiceWithComponents(source, nil, &testEngine{}, asr.Config{
		ModelPath: "missing-recognizer-model",
		VADPath:   "missing-vad-model",
		Language:  langselect.Auto,
	})
	if err := service.Start(); err != nil {
		t.Fatalf("Auto should remain usable with a fallback when LID is unavailable: %v", err)
	}
	status := service.Status()
	if status.State != audio.Recording || !strings.Contains(strings.ToLower(status.LanguageNotice), "unavailable") {
		t.Fatalf("Auto fallback was not clearly reported: %+v", status)
	}
	if status.DetectedLanguage != "" {
		t.Fatalf("fallback language was incorrectly reported as detected: %+v", status)
	}
	if _, err := service.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestAutoFallbackEventIsNotReportedAsDetection(t *testing.T) {
	service := NewServiceWithComponents(&testSource{}, nil, &testEngine{}, asr.Config{Language: langselect.Auto})
	service.onRecognitionEvent(asr.Event{Kind: asr.Language, Text: langselect.English, Confidence: 0})
	status := service.Status()
	if status.DetectedLanguage != "" || !strings.Contains(status.LanguageNotice, "No confident language result") {
		t.Fatalf("fallback was shown as a confident detection: %+v", status)
	}
}

func TestServiceMissingModelIsVisibleAndDoesNotStartMicrophone(t *testing.T) {
	source := &testSource{}
	service := NewServiceWithComponents(source, nil, &testEngine{loadErr: errors.New("model missing")}, asr.Config{})
	if err := service.Start(); err == nil {
		t.Fatal("expected model error")
	}
	status := service.Status()
	if status.State != audio.Idle || status.InferenceState != asr.StreamError || status.InferenceError == "" {
		t.Fatalf("model error was not exposed: %+v", status)
	}
}

func TestServiceLanguageSelectionWhenIdle(t *testing.T) {
	service := NewServiceWithComponents(&testSource{}, nil, &testEngine{}, asr.Config{Language: "en"})
	if err := service.SetLanguage("fa"); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Language; got != "fa" {
		t.Fatalf("selected language = %q", got)
	}
	if err := service.SetLanguage("en,fa"); err == nil {
		t.Fatal("expected rejection of multiple languages")
	}
}

func TestServiceLanguageChangeRestartsASRWithoutStoppingMicrophone(t *testing.T) {
	source := &testSource{}
	engine := &testEngine{}
	service := NewServiceWithComponents(source, nil, engine, asr.Config{ModelPath: "m", VADPath: "v", Language: "en"})
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := service.SetLanguage("fa"); err != nil {
		t.Fatal(err)
	}
	if got := service.Status(); got.State != audio.Recording || got.Language != "fa" {
		t.Fatalf("status after changing language while recording = %+v", got)
	}
	if len(engine.loaded) != 2 || engine.loaded[0] != "en" || engine.loaded[1] != "fa" {
		t.Fatalf("engine load languages = %v, want [en fa]", engine.loaded)
	}
	status, err := service.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if status.Commits != 2 {
		t.Fatalf("commits after live language switch = %d, want 2 (one per recognizer segment)", status.Commits)
	}
}

func TestServiceShutdownStopsCaptureAndInference(t *testing.T) {
	service := NewServiceWithComponents(&testSource{}, nil, &testEngine{}, asr.Config{ModelPath: "m", VADPath: "v", Language: "en"})
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if status := service.Status(); status.State != audio.Idle || status.InferenceState != asr.StreamIdle {
		t.Fatalf("shutdown left resources active: %+v", status)
	}
}

func TestReplacementEventDoesNotOverwriteCommittedText(t *testing.T) {
	service := NewServiceWithComponents(&testSource{}, nil, &testEngine{}, asr.Config{Language: "en"})
	if err := service.session.Start(); err != nil {
		t.Fatal(err)
	}
	service.onRecognitionEvent(asr.Event{Kind: asr.Commit, ID: 1, Text: "committed words"})
	service.onRecognitionEvent(asr.Event{Kind: asr.Replace, Text: "replacement draft"})
	status := service.Status()
	if status.Committed != "committed words" || status.Commits != 1 {
		t.Fatalf("replacement changed committed text: %+v", status)
	}
	if status.InferenceState != asr.StreamError || status.InferenceError == "" {
		t.Fatalf("replacement event was not surfaced as an error: %+v", status)
	}
}

type testInjector struct {
	captures int
	target   injection.Target
	inserted []string
	err      error
}

func (i *testInjector) CaptureTarget() (injection.Target, error) {
	i.captures++
	i.target = injection.Target{NativeID: "test-window", Generation: 42}
	return i.target, nil
}
func (i *testInjector) Insert(target injection.Target, text string) error {
	if target != i.target {
		return errors.New("unexpected insertion target")
	}
	i.inserted = append(i.inserted, text)
	return i.err
}

type commitEngine struct{}

func (commitEngine) Load(string, string, string) error { return nil }
func (commitEngine) Push([]float32) ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Partial, Text: "temporary"}, {Kind: asr.Commit, ID: 1, Text: "hello,"}}, nil
}
func (commitEngine) Finish() ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Commit, ID: 2, Text: "world!\n"}}, nil
}
func (commitEngine) Close() error { return nil }

func TestServiceInjectsOnlyFinalCommitsAtCapturedTarget(t *testing.T) {
	source := &testSource{}
	injector := &testInjector{}
	service := NewServiceWithInjector(source, nil, commitEngine{}, asr.Config{Language: "en"}, injector)
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	source.callbacks.Chunk(audio.Chunk{SampleRate: audio.SampleRate, Samples: []float32{0.25}})
	if _, err := service.Stop(); err != nil {
		t.Fatal(err)
	}
	if injector.captures != 1 || len(injector.inserted) != 2 {
		t.Fatalf("capture/insertion calls = %d/%d, want 1/2", injector.captures, len(injector.inserted))
	}
	if injector.inserted[0] != "hello," || injector.inserted[1] != " world!\n" {
		t.Fatalf("injected commits = %#v", injector.inserted)
	}
}

type wordTestInjector struct {
	testInjector
	wordBatches [][]string
}

func (i *wordTestInjector) InsertWords(target injection.Target, words []string) error {
	if target != i.target {
		return errors.New("unexpected word insertion target")
	}
	i.wordBatches = append(i.wordBatches, append([]string(nil), words...))
	return nil
}

func TestServicePreservesFinalWordBoundariesForSmoothInsertion(t *testing.T) {
	injector := &wordTestInjector{}
	service := NewServiceWithInjector(&testSource{}, nil, &testEngine{}, asr.Config{Language: "en"}, injector)
	if err := service.session.Start(); err != nil {
		t.Fatal(err)
	}
	injector.target = injection.Target{NativeID: "test-window", Generation: 42}
	service.target, service.hasTarget = injector.target, true

	service.startInsertionWorker()
	service.onRecognitionEvent(asr.Event{Kind: asr.Commit, ID: 1, Text: "Hello,", Words: []asr.Word{
		{Text: "Hello"},
		{Text: ",", Join: true},
	}})
	service.onRecognitionEvent(asr.Event{Kind: asr.Commit, ID: 2, Text: "world!", Words: []asr.Word{
		{Text: "world"},
		{Text: "!", Join: true},
	}})
	service.stopInsertionWorker()

	status := service.Status()
	if status.Committed != "Hello, world!" || status.Commits != 2 {
		t.Fatalf("formatted committed text = %+v, want Hello, world! with two commits", status)
	}
	want := [][]string{{"Hello,"}, {" world!"}}
	if len(injector.wordBatches) != len(want) {
		t.Fatalf("word batches = %#v, want %#v", injector.wordBatches, want)
	}
	for i := range want {
		if strings.Join(injector.wordBatches[i], "|") != strings.Join(want[i], "|") {
			t.Fatalf("word batch %d = %#v, want %#v", i, injector.wordBatches[i], want[i])
		}
	}
}

type wordCommitEngine struct{ testEngine }

func (*wordCommitEngine) Push([]float32) ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Commit, ID: 1, Text: "Hello, world!", Words: []asr.Word{
		{Text: "Hello"},
		{Text: ",", Join: true},
		{Text: "world"},
		{Text: "!", Join: true},
	}}}, nil
}
func (*wordCommitEngine) Finish() ([]asr.Event, error) { return nil, nil }

func TestServiceDrainsProgressiveWordQueueBeforeStopReturns(t *testing.T) {
	source := &testSource{}
	injector := &wordTestInjector{}
	service := NewServiceWithInjector(source, nil, &wordCommitEngine{}, asr.Config{Language: "en"}, injector)
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	source.callbacks.Chunk(audio.Chunk{SampleRate: audio.SampleRate, Samples: []float32{0.25}})
	status, err := service.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if status.Committed != "Hello, world!" {
		t.Fatalf("committed text = %q, want %q", status.Committed, "Hello, world!")
	}
	want := [][]string{{"Hello,", " world!"}}
	if len(injector.wordBatches) != len(want) {
		t.Fatalf("word batches = %#v, want %#v", injector.wordBatches, want)
	}
	if strings.Join(injector.wordBatches[0], "|") != strings.Join(want[0], "|") {
		t.Fatalf("inserted words = %#v, want %#v", injector.wordBatches[0], want[0])
	}
}

func TestServicePreservesFocusChangeInsertionFailure(t *testing.T) {
	source := &testSource{}
	injector := &testInjector{err: injection.ErrFocusChanged}
	service := NewServiceWithInjector(source, nil, commitEngine{}, asr.Config{Language: "en"}, injector)
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	source.callbacks.Chunk(audio.Chunk{SampleRate: audio.SampleRate, Samples: []float32{0.25}})
	status, stopErr := service.Stop()
	if stopErr != nil {
		t.Fatalf("Stop returned capture/stream error: %v", stopErr)
	}
	if status.InferenceState != asr.StreamError || !strings.Contains(status.InferenceError, injection.ErrFocusChanged.Error()) {
		t.Fatalf("focus-change insertion failure was lost on Stop: %+v", status)
	}
}

type autoDetector struct {
	prediction langselect.Prediction
	loads      int
	closes     int
}

func (d *autoDetector) Load(string, string) error {
	d.loads++
	return nil
}
func (d *autoDetector) Detect([]float32) (langselect.Prediction, error) {
	return d.prediction, nil
}
func (d *autoDetector) Close() error {
	d.closes++
	return nil
}

func TestServiceAutoModePublishesDetectedLanguageAndReusesDetector(t *testing.T) {
	source := &testSource{}
	detector := &autoDetector{prediction: langselect.Prediction{Language: "fa", Confidence: 0.9}}
	service := NewServiceWithComponents(source, nil, &testEngine{}, asr.Config{ModelPath: "m", VADPath: "v", LidModelPath: "lid", Language: langselect.Auto})
	service.detector = detector
	for session := 0; session < 2; session++ {
		if err := service.Start(); err != nil {
			t.Fatal(err)
		}
		chunk := make([]float32, 320)
		for i := 0; i < 40; i++ {
			source.callbacks.Chunk(audio.Chunk{SampleRate: audio.SampleRate, Samples: chunk})
		}
		status, err := service.Stop()
		if err != nil {
			t.Fatal(err)
		}
		if status.Language != langselect.Auto || status.DetectedLanguage != "fa" {
			t.Fatalf("session %d status = %+v", session, status)
		}
	}
	if detector.loads != 1 {
		t.Fatalf("detector loads = %d, want 1 reused load", detector.loads)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if detector.closes != 1 {
		t.Fatalf("detector closes = %d, want 1", detector.closes)
	}
}
