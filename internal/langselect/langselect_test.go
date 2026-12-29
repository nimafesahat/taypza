package langselect

import (
	"errors"
	"testing"
)

type fakeDetector struct {
	predictions []Prediction
	errs        []error
	calls       int
}

func (d *fakeDetector) Detect([]float32) (Prediction, error) {
	index := d.calls
	d.calls++
	if index < len(d.errs) && d.errs[index] != nil {
		return Prediction{}, d.errs[index]
	}
	if index < len(d.predictions) {
		return d.predictions[index], nil
	}
	return Prediction{}, ErrNoSpeech
}

func TestValidateAndNormalize(t *testing.T) {
	for _, mode := range []string{"auto", "en", "fa", " AUTO ", "Fa"} {
		if err := Validate(mode); err != nil {
			t.Fatalf("Validate(%q) = %v", mode, err)
		}
	}
	for _, mode := range []string{"en,fa", "de", "window"} {
		if err := Validate(mode); err == nil {
			t.Fatalf("Validate(%q) unexpectedly succeeded", mode)
		}
	}
	if Normalize("") != Auto {
		t.Fatalf("empty mode did not normalize to auto")
	}
}

func TestSelectorWaitsForConfidenceThenDecidesOnce(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{
		{Language: "fa", Confidence: 0.40},
		{Language: "fa", Confidence: 0.85},
		{Language: "en", Confidence: 0.99},
	}}
	selector := NewSelector(Options{Detector: detector})
	chunk := make([]float32, 3200) // 0.2 s
	if _, ok := selector.Push(chunk); ok {
		t.Fatal("decided before first check")
	}
	var decision Decision
	decided := false
	pushes := 0
	for i := 0; i < 10 && !decided; i++ {
		decision, decided = selector.Push(chunk)
		pushes++
	}
	if !decided {
		t.Fatal("did not decide after confident result")
	}
	if decision.Language != "fa" || !decision.Detected || len(decision.Audio) != 19200 || pushes != 5 {
		t.Fatalf("decision language=%s detected=%v samples=%d after %d pushes calls=%d", decision.Language, decision.Detected, len(decision.Audio), pushes, detector.calls)
	}
	again, ok := selector.Push(chunk)
	if !ok || again.Language != "fa" || len(again.Audio) != len(decision.Audio) {
		t.Fatalf("selector switched after deciding: %+v", again)
	}
	if detector.calls != 2 {
		t.Fatalf("detector calls = %d, want 2", detector.calls)
	}
}

func TestSelectorFallsBackAtMaxWindowOnLowConfidence(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: "fa", Confidence: 0.30}}}
	selector := NewSelector(Options{Detector: detector, Fallback: "en", FirstCheckSamples: 100, CheckIntervalSamples: 100, MaxSamples: 200})
	chunk := make([]float32, 100)
	if _, ok := selector.Push(chunk); ok {
		t.Fatal("decided on low confidence before max")
	}
	decision, ok := selector.Push(chunk)
	if !ok {
		t.Fatal("did not resolve at max window")
	}
	if decision.Language != "en" || decision.Detected {
		t.Fatalf("fallback decision = %+v", decision)
	}
}

func TestSelectorAcceptsShortUtteranceOnFinish(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: "fa", Confidence: 0.62}}}
	selector := NewSelector(Options{Detector: detector})
	decision, ok := selector.Push(make([]float32, 1600))
	if ok {
		t.Fatal("decided before first check window")
	}
	decision, ok = selector.Finish()
	if !ok || decision.Language != "fa" || !decision.Detected {
		t.Fatalf("finish decision = %+v", decision)
	}
}

func TestSelectorPreservesAudioInOversizedChunk(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: "fa", Confidence: 0.90}}}
	selector := NewSelector(Options{Detector: detector, FirstCheckSamples: 100, CheckIntervalSamples: 100, MaxSamples: 100})
	chunk := make([]float32, 250)
	decision, ok := selector.Push(chunk)
	if !ok || decision.Language != "fa" || len(decision.Audio) != len(chunk) {
		t.Fatalf("oversized chunk decision = lang %q samples %d ok=%v, want fa/%d", decision.Language, len(decision.Audio), ok, len(chunk))
	}
}

func TestSelectorNoSpeechUsesConfiguredFallback(t *testing.T) {
	detector := &fakeDetector{errs: []error{ErrNoSpeech}}
	selector := NewSelector(Options{Detector: detector, Fallback: "fa", FirstCheckSamples: 100, CheckIntervalSamples: 100, MaxSamples: 100})
	decision, ok := selector.Push(make([]float32, 100))
	if !ok || decision.Language != "fa" || decision.Detected {
		t.Fatalf("no-speech decision = %+v, ok=%v", decision, ok)
	}
}

func TestSelectorDetectorFailureFallsBackWithoutBlocking(t *testing.T) {
	detector := &fakeDetector{errs: []error{errors.New("model error")}}
	selector := NewSelector(Options{Detector: detector, Fallback: "en"})
	decision, ok := selector.Push(make([]float32, 12800))
	if !ok || decision.Language != "en" || decision.Detected {
		t.Fatalf("error decision = %+v, ok=%v", decision, ok)
	}
}
