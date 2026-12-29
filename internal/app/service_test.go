package app

import (
	"errors"
	"strings"
	"testing"

	"voxtype/internal/asr"
	"voxtype/internal/audio"
	"voxtype/internal/injection"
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

type testEngine struct{ loadErr error }

func (e *testEngine) Load(string, string, string) error { return e.loadErr }
func (*testEngine) Push([]float32) ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Partial, Text: "temporary"}}, nil
}
func (*testEngine) Finish() ([]asr.Event, error) {
	return []asr.Event{{Kind: asr.Commit, ID: 1, Text: "final words"}}, nil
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

func TestServiceLanguageSelectionIsSessionScoped(t *testing.T) {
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
