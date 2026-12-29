package langselect

import (
	"errors"
	"math"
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

func testOptions(detector Detector) Options {
	return Options{
		Detector:             detector,
		Fallback:             English,
		FirstCheckSamples:    100,
		CheckIntervalSamples: 100,
		MaxSamples:           400,
		FastConfidence:       0.95,
		MinConfidence:        0.74,
		LowConfidence:        0.62,
	}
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
		t.Fatal("empty mode did not normalize to auto")
	}
}

func TestSelectorUsesLatestPredictionAfterLongerWindow(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{
		{Language: Persian, Confidence: 0.82},
		{Language: Persian, Confidence: 0.84},
		{Language: English, Confidence: 0.99},
	}}
	selector := NewSelector(testOptions(detector))
	chunk := make([]float32, 100)

	if _, ok := selector.Push(chunk); ok {
		t.Fatal("medium-confidence result should wait for more context")
	}
	decision, ok := selector.Push(chunk)
	if !ok || decision.Language != Persian || !decision.Detected || decision.Confidence != 0.84 {
		t.Fatalf("stable decision = %+v, ok=%v; want Persian after evaluating the longer window", decision, ok)
	}
	again, ok := selector.Push(chunk)
	if !ok || again.Language != Persian || len(again.Audio) != 200 {
		t.Fatalf("selector changed after deciding: %+v", again)
	}
	if detector.calls != 2 {
		t.Fatalf("detector calls = %d, want 2", detector.calls)
	}
}

func TestSelectorAcceptsVeryHighConfidenceImmediately(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: 0.97}}}
	selector := NewSelector(testOptions(detector))
	decision, ok := selector.Push(make([]float32, 100))
	if !ok || decision.Language != Persian || !decision.Detected || detector.calls != 1 {
		t.Fatalf("high-confidence decision = %+v, ok=%v, calls=%d", decision, ok, detector.calls)
	}
}

func TestSelectorUsesLatestLongerWindowInsteadOfOverlappingVotes(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{
		{Language: Persian, Confidence: 0.82},
		{Language: English, Confidence: 0.81},
	}}
	selector := NewSelector(testOptions(detector))
	chunk := make([]float32, 100)
	if _, ok := selector.Push(chunk); ok {
		t.Fatal("medium-confidence first window should wait for more context")
	}
	decision, ok := selector.Push(chunk)
	if !ok || decision.Language != English || !decision.Detected || detector.calls != 2 {
		t.Fatalf("decision from latest longer window = %+v, ok=%v, calls=%d", decision, ok, detector.calls)
	}
}

func TestSelectorFallsBackAtMaximumOnLowConfidence(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{
		{Language: Persian, Confidence: 0.40},
		{Language: Persian, Confidence: 0.45},
	}}
	opts := testOptions(detector)
	opts.MaxSamples = 200
	selector := NewSelector(opts)
	chunk := make([]float32, 100)
	if _, ok := selector.Push(chunk); ok {
		t.Fatal("decided on low confidence before max")
	}
	decision, ok := selector.Push(chunk)
	if !ok || decision.Language != English || decision.Detected {
		t.Fatalf("max-window fallback = %+v, ok=%v", decision, ok)
	}
}

func TestSelectorAcceptsShortUtteranceOnlyAtFinish(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: 0.64}}}
	opts := testOptions(detector)
	opts.FirstCheckSamples = 200
	selector := NewSelector(opts)
	if _, ok := selector.Push(make([]float32, 100)); ok {
		t.Fatal("decided before first check window")
	}
	decision, ok := selector.Finish()
	if !ok || decision.Language != Persian || !decision.Detected || decision.Confidence != 0.64 {
		t.Fatalf("short utterance decision = %+v, ok=%v", decision, ok)
	}
}

func TestFinishDoesNotCountTheSameAudioTwice(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: 0.82}}}
	selector := NewSelector(testOptions(detector))
	if _, ok := selector.Push(make([]float32, 100)); ok {
		t.Fatal("one medium-confidence result should not immediately decide")
	}
	decision, ok := selector.Finish()
	if !ok || !decision.Detected || decision.Language != Persian {
		t.Fatalf("short final decision = %+v, ok=%v", decision, ok)
	}
	if detector.calls != 1 {
		t.Fatalf("Finish re-ran detector on identical audio: calls=%d", detector.calls)
	}
}

func TestSelectorPreservesAudioInOversizedChunk(t *testing.T) {
	detector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: 0.99}}}
	opts := testOptions(detector)
	opts.MaxSamples = 100
	selector := NewSelector(opts)
	chunk := make([]float32, 250)
	decision, ok := selector.Push(chunk)
	if !ok || decision.Language != Persian || len(decision.Audio) != len(chunk) {
		t.Fatalf("oversized chunk decision = lang %q samples %d ok=%v, want fa/%d", decision.Language, len(decision.Audio), ok, len(chunk))
	}
}

func TestSelectorNoSpeechUsesConfiguredFallback(t *testing.T) {
	detector := &fakeDetector{errs: []error{ErrNoSpeech}}
	opts := testOptions(detector)
	opts.Fallback = Persian
	opts.MaxSamples = 100
	selector := NewSelector(opts)
	decision, ok := selector.Push(make([]float32, 100))
	if !ok || decision.Language != Persian || decision.Detected {
		t.Fatalf("no-speech decision = %+v, ok=%v", decision, ok)
	}
}

func TestSelectorDetectorFailureFallsBackWithoutBlocking(t *testing.T) {
	detector := &fakeDetector{errs: []error{errors.New("model error")}}
	opts := testOptions(detector)
	selector := NewSelector(opts)
	decision, ok := selector.Push(make([]float32, 100))
	if !ok || decision.Language != English || decision.Detected {
		t.Fatalf("error decision = %+v, ok=%v", decision, ok)
	}
}

func TestSelectorRejectsInvalidConfidence(t *testing.T) {
	validDetector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: 0.99}}}
	validSelector := NewSelector(testOptions(validDetector))
	decision, ok := validSelector.Push(make([]float32, 100))
	if !ok || !decision.Detected || decision.Language != Persian {
		t.Fatalf("valid confidence was not accepted: %+v, ok=%v", decision, ok)
	}

	nanDetector := &fakeDetector{predictions: []Prediction{{Language: Persian, Confidence: float32(math.NaN())}}}
	nanSelector := NewSelector(testOptions(nanDetector))
	decision, ok = nanSelector.Push(make([]float32, 100))
	if !ok || decision.Detected || decision.Language != English {
		t.Fatalf("invalid NaN confidence was accepted: %+v, ok=%v", decision, ok)
	}
}

func TestSelectorNormalizesThresholds(t *testing.T) {
	selector := NewSelector(Options{
		Fallback:       "invalid",
		FastConfidence: 0.60,
		MinConfidence:  0.80,
		LowConfidence:  0.90,
	})
	if selector.opts.Fallback != English || selector.opts.FastConfidence != selector.opts.MinConfidence || selector.opts.LowConfidence != selector.opts.MinConfidence {
		t.Fatalf("threshold normalization = %+v", selector.opts)
	}
}
