package audio

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"
)

type mockSource struct {
	callbacks    Callbacks
	startErr     error
	stopErr      error
	startEntered chan struct{}
	startRelease chan struct{}
	stopEntered  chan struct{}
	stopRelease  chan struct{}
}

func (s *mockSource) Start(_ Config, callbacks Callbacks) error {
	s.callbacks = callbacks
	if s.startEntered != nil {
		close(s.startEntered)
	}
	if s.startRelease != nil {
		<-s.startRelease
	}
	return s.startErr
}

func (s *mockSource) Stop() error {
	if s.stopEntered != nil {
		close(s.stopEntered)
	}
	if s.stopRelease != nil {
		<-s.stopRelease
	}
	return s.stopErr
}

func TestRecorderLifecycleAndStreamingChunks(t *testing.T) {
	source := &mockSource{startEntered: make(chan struct{}), startRelease: make(chan struct{})}
	chunks := make(chan Chunk, 1)
	recorder := NewRecorder(source, func(chunk Chunk) { chunks <- chunk })
	startResult := make(chan error, 1)
	go func() { startResult <- recorder.Start() }()
	wait(t, source.startEntered)
	if got := recorder.Status().State; got != Starting {
		t.Fatalf("state while starting = %q, want %q", got, Starting)
	}
	close(source.startRelease)
	if err := <-startResult; err != nil {
		t.Fatal(err)
	}
	if got := recorder.Status().State; got != Recording {
		t.Fatalf("state after start = %q, want %q", got, Recording)
	}

	want := Chunk{SampleRate: SampleRate, Samples: []float32{0.1, -0.2}}
	source.callbacks.Chunk(want)
	if got := <-chunks; got.SampleRate != want.SampleRate || !reflect.DeepEqual(got.Samples, want.Samples) {
		t.Fatalf("captured chunk = %+v, want %+v", got, want)
	}

	source.stopEntered = make(chan struct{})
	source.stopRelease = make(chan struct{})
	stopResult := make(chan error, 1)
	go func() { stopResult <- recorder.Stop() }()
	wait(t, source.stopEntered)
	if got := recorder.Status().State; got != Stopping {
		t.Fatalf("state while stopping = %q, want %q", got, Stopping)
	}
	close(source.stopRelease)
	if err := <-stopResult; err != nil {
		t.Fatal(err)
	}
	if got := recorder.Status().State; got != Idle {
		t.Fatalf("state after stop = %q, want %q", got, Idle)
	}
}

func TestRecorderStartFailureAndRetry(t *testing.T) {
	startErr := errors.New("permission denied")
	source := &mockSource{startErr: startErr}
	recorder := NewRecorder(source, nil)
	if err := recorder.Start(); !errors.Is(err, startErr) {
		t.Fatalf("Start error = %v, want wrapped %v", err, startErr)
	}
	status := recorder.Status()
	if status.State != Error || status.Error == "" {
		t.Fatalf("status after start failure = %+v", status)
	}

	source.startErr = nil
	if err := recorder.Start(); err != nil {
		t.Fatalf("retry Start: %v", err)
	}
	if got := recorder.Status().State; got != Recording {
		t.Fatalf("state after retry = %q, want %q", got, Recording)
	}
}

func TestRecorderAsyncDeviceFailureAndStopFailure(t *testing.T) {
	source := &mockSource{}
	recorder := NewRecorder(source, nil)
	if err := recorder.Start(); err != nil {
		t.Fatal(err)
	}
	source.callbacks.Error(errors.New("device disconnected"))
	if status := recorder.Status(); status.State != Error || status.Error != "device disconnected" {
		t.Fatalf("status after device failure = %+v", status)
	}

	source.stopErr = errors.New("device cleanup failed")
	if err := recorder.Stop(); !errors.Is(err, source.stopErr) {
		t.Fatalf("Stop error = %v, want wrapped %v", err, source.stopErr)
	}
	if got := recorder.Status().State; got != Error {
		t.Fatalf("state after stop failure = %q, want %q", got, Error)
	}
}

func TestRecorderRejectsDuplicateStartAndIdleStop(t *testing.T) {
	recorder := NewRecorder(&mockSource{}, nil)
	if err := recorder.Stop(); !errors.Is(err, ErrNotRecording) {
		t.Fatalf("idle Stop error = %v, want %v", err, ErrNotRecording)
	}
	if err := recorder.Start(); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Start(); !errors.Is(err, ErrAlreadyRecording) {
		t.Fatalf("duplicate Start error = %v, want %v", err, ErrAlreadyRecording)
	}
}

func TestRecorderClampsFiniteOutOfRangeSamples(t *testing.T) {
	source := &mockSource{}
	chunks := make(chan Chunk, 1)
	recorder := NewRecorder(source, func(chunk Chunk) { chunks <- chunk })
	if err := recorder.Start(); err != nil {
		t.Fatal(err)
	}
	nan := float32(math.NaN())
	source.callbacks.Chunk(Chunk{SampleRate: SampleRate, Samples: []float32{1.25, -1.5, 0.25, nan}})
	got := <-chunks
	if got.Samples[0] != 1 || got.Samples[1] != -1 || got.Samples[2] != 0.25 || !math.IsNaN(float64(got.Samples[3])) {
		t.Fatalf("clamped samples = %v, want [1 -1 0.25 NaN]", got.Samples)
	}
	if err := recorder.Stop(); err != nil {
		t.Fatal(err)
	}
}

func wait(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for mocked audio source")
	}
}
