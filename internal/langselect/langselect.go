// Package langselect contains platform-independent spoken-language selection.
// It chooses one TinyASR language for a dictation session and never switches
// language in the middle of a session.
package langselect

import (
	"errors"
	"math"
	"strings"
)

const (
	Auto    = "auto"
	English = "en"
	Persian = "fa"

	// DefaultFallback is used when audio cannot be identified.
	DefaultFallback = English
)

var (
	ErrNoSpeech    = errors.New("no speech detected")
	ErrUnavailable = errors.New("language detection is unavailable")
)

// Normalize trims and lowercases a language mode. An empty value means Auto.
func Normalize(mode string) string {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return Auto
	}
	return mode
}

// Validate checks that mode is one of the supported language modes.
func Validate(mode string) error {
	switch Normalize(mode) {
	case Auto, English, Persian:
		return nil
	default:
		return errors.New("language must be auto, en, or fa")
	}
}

// Prediction is the result of spoken-language identification.
type Prediction struct {
	Language   string
	Confidence float32
}

// Detector identifies spoken language from mono 16 kHz float32 audio.
// It returns ErrNoSpeech when the audio has no usable speech.
type Detector interface {
	Detect(samples []float32) (Prediction, error)
}

// Options configures a Selector. Zero values use the production defaults.
type Options struct {
	Detector             Detector
	Fallback             string
	FirstCheckSamples    int
	CheckIntervalSamples int
	MaxSamples           int
	FastConfidence       float32
	MinConfidence        float32
	LowConfidence        float32
}

const (
	sampleRate = 16000

	// TinyLID's own documentation recommends deciding after a few seconds of
	// speech. The selector samples a longer window than the earlier 1.2 s
	// implementation, which could classify only a short phonetic fragment.
	defaultFirstCheck     = sampleRate * 24 / 10 // 2.4 s
	defaultCheckInterval  = sampleRate * 6 / 10  // 0.6 s of additional context
	defaultMaxSamples     = sampleRate * 45 / 10 // 4.5 s
	defaultFastConfidence = float32(0.95)
	defaultMinConfidence  = float32(0.74)
	defaultLowConfidence  = float32(0.62)
)

// Decision is the resolved language plus the audio buffered while deciding.
// Stream replays Audio into the recognizer so no speech is lost.
type Decision struct {
	Language   string
	Confidence float32
	Detected   bool
	Audio      []float32
}

// Selector buffers the beginning of a session until TinyLID has enough context
// to make a reliable decision. A very high-confidence result can be accepted
// from the first window; medium-confidence results are evaluated once on a
// later, longer window. Predictions on overlapping audio are not treated as
// independent confirmations. A short utterance is resolved once at Stop.
type Selector struct {
	opts      Options
	buffer    []float32
	nextCheck int
	decided   bool
	decision  Decision

	lastCheckSamples int
	lastPrediction   Prediction
	hasPrediction    bool
}

func NewSelector(opts Options) *Selector {
	if opts.Fallback != English && opts.Fallback != Persian {
		opts.Fallback = DefaultFallback
	}
	if opts.FirstCheckSamples <= 0 {
		opts.FirstCheckSamples = defaultFirstCheck
	}
	if opts.CheckIntervalSamples <= 0 {
		opts.CheckIntervalSamples = defaultCheckInterval
	}
	if opts.MaxSamples <= 0 || opts.MaxSamples < opts.FirstCheckSamples {
		opts.MaxSamples = defaultMaxSamples
	}
	if opts.MaxSamples < opts.FirstCheckSamples {
		opts.FirstCheckSamples = opts.MaxSamples
	}
	if opts.FastConfidence <= 0 {
		opts.FastConfidence = defaultFastConfidence
	}
	if opts.MinConfidence <= 0 {
		opts.MinConfidence = defaultMinConfidence
	}
	if opts.LowConfidence <= 0 {
		opts.LowConfidence = defaultLowConfidence
	}
	if opts.LowConfidence > opts.MinConfidence {
		opts.LowConfidence = opts.MinConfidence
	}
	if opts.FastConfidence < opts.MinConfidence {
		opts.FastConfidence = opts.MinConfidence
	}
	return &Selector{opts: opts, nextCheck: opts.FirstCheckSamples}
}

func (s *Selector) Decided() bool { return s.decided }

// Decision returns the current decision when one has been made.
func (s *Selector) Decision() (Decision, bool) { return s.decision, s.decided }

// Push adds audio to the pending buffer. It returns a decision once the
// language is resolved. The returned Decision.Audio includes every sample.
func (s *Selector) Push(samples []float32) (Decision, bool) {
	if s.decided {
		return s.decision, true
	}
	if len(samples) > 0 {
		// MaxSamples controls when to stop waiting; it never truncates the audio
		// that must be replayed into TinyASR after the language is selected.
		s.buffer = append(s.buffer, samples...)
	}
	if len(s.buffer) >= s.opts.MaxSamples {
		return s.resolve(true)
	}
	if len(s.buffer) >= s.nextCheck {
		s.nextCheck = len(s.buffer) + s.opts.CheckIntervalSamples
		if decision, ok := s.resolve(false); ok {
			return decision, true
		}
	}
	return Decision{}, false
}

// Finish resolves the language with whatever audio was buffered. If a recent
// prediction already exists, it is reused rather than running the detector on
// the same sample buffer a second time.
func (s *Selector) Finish() (Decision, bool) {
	if s.decided {
		return s.decision, true
	}
	return s.resolve(true)
}

func (s *Selector) resolve(final bool) (Decision, bool) {
	if s.opts.Detector == nil || len(s.buffer) == 0 {
		if !final {
			return Decision{}, false
		}
		return s.finishWithFallback()
	}

	// Only evaluate when fresh audio has arrived. Finish must not run the
	// detector again against the exact same cumulative window that Push used.
	if len(s.buffer) > s.lastCheckSamples {
		s.lastCheckSamples = len(s.buffer)
		prediction, err := s.opts.Detector.Detect(s.buffer)
		if err != nil {
			if errors.Is(err, ErrNoSpeech) {
				// Keep the last valid result: a later window can contain mostly
				// silence after the original speech and fail VAD.
			} else {
				// Detection is an enhancement, not a reason to block dictation.
				return s.finishWithFallback()
			}
		} else {
			if !validConfidence(prediction.Confidence) {
				return s.finishWithFallback()
			}
			language := Normalize(prediction.Language)
			if language == English || language == Persian {
				s.lastPrediction = Prediction{Language: language, Confidence: prediction.Confidence}
				s.hasPrediction = true
			} else {
				s.hasPrediction = false
			}
		}
	}

	if s.hasPrediction {
		// A very strong first-window result is useful for keeping latency low.
		if s.lastPrediction.Confidence >= s.opts.FastConfidence {
			return s.finishWithPrediction()
		}
		// The second look is deliberately a longer audio window (not a second
		// vote over almost-identical audio). Accept its result once there is at
		// least another interval of context.
		mediumWindow := s.opts.FirstCheckSamples + s.opts.CheckIntervalSamples
		if len(s.buffer) >= mediumWindow && s.lastPrediction.Confidence >= s.opts.MinConfidence {
			return s.finishWithPrediction()
		}
	}

	if !final {
		return Decision{}, false
	}

	// Very short phrases may finish before a second window is available. Accept
	// a modest final confidence; otherwise use the configured fallback rather
	// than presenting an uncertain guess as a successful detection.
	if s.hasPrediction && s.lastPrediction.Confidence >= s.opts.LowConfidence {
		return s.finishWithPrediction()
	}
	return s.finishWithFallback()
}

func validConfidence(confidence float32) bool {
	return !math.IsNaN(float64(confidence)) && !math.IsInf(float64(confidence), 0) && confidence >= 0 && confidence <= 1
}

func (s *Selector) finishWithPrediction() (Decision, bool) {
	s.decided = true
	s.decision = Decision{
		Language:   s.lastPrediction.Language,
		Confidence: s.lastPrediction.Confidence,
		Detected:   true,
		Audio:      s.buffer,
	}
	return s.decision, true
}

func (s *Selector) finishWithFallback() (Decision, bool) {
	s.decided = true
	s.decision = Decision{Language: s.opts.Fallback, Audio: s.buffer}
	return s.decision, true
}

// ForceDecision resolves a selector with a fallback language and no audio.
// It is used when language detection is unavailable.
func ForceDecision(fallback string) Decision {
	if fallback != English && fallback != Persian {
		fallback = DefaultFallback
	}
	return Decision{Language: fallback}
}
