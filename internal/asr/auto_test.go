package asr

import (
	"errors"
	"sync"
	"testing"

	"voxtype/internal/langselect"
)

type autoTestEngine struct {
	mu         sync.Mutex
	languages  []string
	pushes     [][]float32
	finished   int
	closed     int
	loadErr    error
	loaded     bool
	loadOrder  []string
	loadCalled int
}

func (e *autoTestEngine) Load(_ string, _ string, language string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.loadCalled++
	e.loadOrder = append(e.loadOrder, language)
	if e.loadErr != nil {
		return e.loadErr
	}
	e.languages = append(e.languages, language)
	e.loaded = true
	return nil
}

func (e *autoTestEngine) Push(samples []float32) ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pushes = append(e.pushes, append([]float32(nil), samples...))
	return []Event{{Kind: Partial, Text: "draft"}}, nil
}

func (e *autoTestEngine) Finish() ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.finished++
	return []Event{{Kind: Commit, ID: 1, Text: "final"}}, nil
}

func (e *autoTestEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed++
	return nil
}

type autoTestDetector struct {
	mu         sync.Mutex
	prediction langselect.Prediction
	err        error
	calls      int
}

func (d *autoTestDetector) Detect([]float32) (langselect.Prediction, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	return d.prediction, d.err
}

func TestStreamAutoDetectsLanguageBuffersAudioAndReplaysInOrder(t *testing.T) {
	engine := &autoTestEngine{}
	detector := &autoTestDetector{prediction: langselect.Prediction{Language: "fa", Confidence: 0.9}}
	var events []Event
	stream := NewStream(engine, Config{ModelPath: "m", VADPath: "v", Language: langselect.Auto, Detector: detector}, func(event Event) {
		events = append(events, event)
	}, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	chunkA := make([]float32, 320)
	for i := range chunkA {
		chunkA[i] = 0.1
	}
	chunkB := make([]float32, 320)
	for i := range chunkB {
		chunkB[i] = -0.1
	}
	for i := 0; i < 40; i++ { // 12800 samples, first check window
		if err := stream.Submit(chunkA); err != nil {
			t.Fatal(err)
		}
	}
	if err := stream.Stop(); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.loadCalled != 1 || len(engine.languages) != 1 || engine.languages[0] != "fa" {
		t.Fatalf("engine loads = %d languages=%v", engine.loadCalled, engine.languages)
	}
	if len(engine.pushes) != 40 {
		t.Fatalf("replayed chunks = %d, want 40", len(engine.pushes))
	}
	for i, pushed := range engine.pushes {
		if len(pushed) != 320 || pushed[0] != 0.1 {
			t.Fatalf("chunk %d out of order or wrong size: %v", i, pushed[:min(3, len(pushed))])
		}
	}
	foundLanguage := false
	for _, event := range events {
		if event.Kind == Language && event.Text == "fa" && event.Confidence > 0.8 {
			foundLanguage = true
		}
	}
	if !foundLanguage {
		t.Fatalf("language event missing: %+v", events)
	}
}

func TestStreamAutoShortUtteranceResolvesOnStop(t *testing.T) {
	engine := &autoTestEngine{}
	detector := &autoTestDetector{prediction: langselect.Prediction{Language: "en", Confidence: 0.5}}
	stream := NewStream(engine, Config{ModelPath: "m", VADPath: "v", Language: langselect.Auto, Detector: detector}, nil, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Submit([]float32{0.2, 0.1}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Stop(); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.languages) != 1 || engine.languages[0] != "en" || len(engine.pushes) != 1 || engine.finished != 1 {
		t.Fatalf("short utterance engine state: langs=%v pushes=%d finish=%d", engine.languages, len(engine.pushes), engine.finished)
	}
}

func TestStreamAutoUsesFallbackWithoutDetector(t *testing.T) {
	engine := &autoTestEngine{}
	stream := NewStream(engine, Config{ModelPath: "m", VADPath: "v", Language: langselect.Auto, AutoFallback: "fa"}, nil, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Submit([]float32{0.2}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Stop(); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.languages) != 1 || engine.languages[0] != "fa" {
		t.Fatalf("fallback language = %v", engine.languages)
	}
}

func TestStreamAutoSurfacesModelLoadFailure(t *testing.T) {
	engine := &autoTestEngine{loadErr: errors.New("missing model")}
	detector := &autoTestDetector{prediction: langselect.Prediction{Language: "en", Confidence: 0.9}}
	stream := NewStream(engine, Config{ModelPath: "m", VADPath: "v", Language: langselect.Auto, Detector: detector}, nil, nil)
	if err := stream.Start(); err != nil {
		t.Fatal(err)
	}
	_ = stream.Submit(make([]float32, 320))
	for i := 0; i < 39; i++ {
		_ = stream.Submit(make([]float32, 320))
	}
	if err := stream.Stop(); err == nil {
		t.Fatal("expected auto model load failure")
	}
	if status := stream.Status(); status.State != StreamError || status.Error == "" {
		t.Fatalf("status = %+v", status)
	}
}
