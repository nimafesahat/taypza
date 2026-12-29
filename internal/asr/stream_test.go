package asr

import (
	"errors"
	"math"
	"sync"
	"testing"
)

type testEngine struct {
	mu       sync.Mutex
	loadErr  error
	pushErr  error
	loadCall int
	closeN   int
	chunks   [][]float32
}

func (e *testEngine) Load(string, string, string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.loadCall++
	return e.loadErr
}
func (e *testEngine) Push(samples []float32) ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.chunks = append(e.chunks, append([]float32(nil), samples...))
	return []Event{{Kind: Partial, Text: "draft"}}, e.pushErr
}
func (e *testEngine) Finish() ([]Event, error) {
	return []Event{{Kind: Commit, ID: 1, Text: "final"}}, nil
}
func (e *testEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closeN++
	return nil
}

func TestStreamCopiesAudioSerializesLifecycleAndEmitsFinal(t *testing.T) {
	engine := &testEngine{}
	events := make(chan Event, 4)
	stream := NewStream(engine, Config{ModelPath: "m", VADPath: "v", Language: "en"}, func(event Event) {
		events <- event
	}, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	samples := []float32{0.25, -0.5}
	if err := stream.Submit(samples); err != nil {
		t.Fatal(err)
	}
	samples[0] = 0.9
	if err := stream.Stop(); err != nil {
		t.Fatal(err)
	}
	if status := stream.Status(); status.State != StreamIdle {
		t.Fatalf("state after stop = %q", status.State)
	}
	engine.mu.Lock()
	if engine.loadCall != 1 || engine.closeN != 1 || len(engine.chunks) != 1 || engine.chunks[0][0] != 0.25 {
		t.Fatalf("engine lifecycle/audio mismatch: loads=%d closes=%d chunks=%v", engine.loadCall, engine.closeN, engine.chunks)
	}
	engine.mu.Unlock()
	if event := <-events; event.Kind != Partial || event.Text != "draft" {
		t.Fatalf("push event = %+v", event)
	}
	if event := <-events; event.Kind != Commit || event.Text != "final" {
		t.Fatalf("finish event = %+v", event)
	}
}

func TestStreamLoadFailureAndAudioValidation(t *testing.T) {
	engine := &testEngine{loadErr: errors.New("bad model")}
	stream := NewStream(engine, Config{}, nil, nil)
	if err := stream.Start(); err == nil {
		t.Fatal("expected model load error")
	}
	if status := stream.Status(); status.State != StreamError || status.Error == "" {
		t.Fatalf("load error status = %+v", status)
	}
	if err := stream.Submit([]float32{0}); err == nil {
		t.Fatal("submit should fail when stream is not active")
	}

	engine.loadErr = nil
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]float32{nil, make([]float32, maxAudioChunk+1), {2}, {float32(math.Inf(1))}} {
		if err := stream.Submit(bad); err == nil {
			t.Fatalf("Submit(%v) unexpectedly succeeded", bad)
		}
	}
	if err := stream.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamReportsInferenceFailure(t *testing.T) {
	engine := &testEngine{pushErr: errors.New("native failure")}
	failed := make(chan error, 1)
	stream := NewStream(engine, Config{}, nil, func(err error) { failed <- err })
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Submit([]float32{0.1}); err != nil {
		t.Fatal(err)
	}
	if err := <-failed; err == nil {
		t.Fatal("expected async inference error")
	}
	if err := stream.Stop(); err == nil {
		t.Fatal("expected stop to preserve inference failure")
	}
	if status := stream.Status(); status.State != StreamError || status.Error == "" {
		t.Fatalf("stream lost inference failure after stop: %+v", status)
	}
}

type blockingEngine struct {
	started  chan struct{}
	release  chan struct{}
	mu       sync.Mutex
	pushes   int
	finished int
	closed   int
}

func (e *blockingEngine) Load(string, string, string) error { return nil }
func (e *blockingEngine) Push([]float32) ([]Event, error) {
	e.mu.Lock()
	e.pushes++
	first := e.pushes == 1
	e.mu.Unlock()
	if first {
		close(e.started)
		<-e.release
	}
	return nil, nil
}
func (e *blockingEngine) Finish() ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.finished++
	return nil, nil
}
func (e *blockingEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed++
	return nil
}

func TestQueueOverflowReportsRejectedAudioAndDrainsAcceptedAudio(t *testing.T) {
	engine := &blockingEngine{started: make(chan struct{}), release: make(chan struct{})}
	stream := NewStream(engine, Config{}, nil, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Submit([]float32{0.1}); err != nil {
		t.Fatal(err)
	}
	<-engine.started
	for i := 0; i < streamQueueDepth; i++ {
		if err := stream.Submit([]float32{0.2}); err != nil {
			t.Fatalf("accepted queue slot %d: %v", i, err)
		}
	}
	if err := stream.Submit([]float32{0.3}); !errors.Is(err, ErrAudioQueue) {
		t.Fatalf("overflow error = %v, want %v", err, ErrAudioQueue)
	}
	close(engine.release)
	if err := stream.Stop(); !errors.Is(err, ErrAudioQueue) {
		t.Fatalf("Stop error = %v, want %v", err, ErrAudioQueue)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.pushes != streamQueueDepth+1 || engine.finished != 1 || engine.closed != 1 {
		t.Fatalf("accepted audio was not drained and closed: pushes=%d finish=%d close=%d", engine.pushes, engine.finished, engine.closed)
	}
}
