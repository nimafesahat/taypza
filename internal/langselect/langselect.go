// Package langselect contains platform-independent spoken-language selection.
// It chooses one TinyASR language for a dictation session and never switches
// language in the middle of a session.
package langselect

import (
	"errors"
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
	MinConfidence        float32
	LowConfidence        float32
}

const (
	sampleRate           = 16000
	defaultFirstCheck    = sampleRate * 8 / 10  // 0.8 s
	defaultCheckInterval = sampleRate * 4 / 10  // 0.4 s
	defaultMaxSamples    = sampleRate * 25 / 10 // 2.5 s
	defaultMinConfidence = float32(0.65)
	defaultLowConfidence = float32(0.55)
)

// Decision is the resolved language plus the audio buffered while deciding.
// Stream replays Audio into the recognizer so no speech is lost.
type Decision struct {
	Language   string
	Confidence float32
	Detected   bool
	Audio      []float32
}

// Selector buffers the start of a session until the detector is confident
// enough, or until the maximum window is reached and a fallback is needed.
// It decides once per session, so noisy partial results cannot switch language.
type Selector struct {
	opts      Options
	buffer    []float32
	nextCheck int
	decided   bool
	decision  Decision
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
	if opts.MinConfidence <= 0 {
		opts.MinConfidence = defaultMinConfidence
	}
	if opts.LowConfidence <= 0 {
		opts.LowConfidence = defaultLowConfidence
	}
	if opts.LowConfidence > opts.MinConfidence {
		opts.LowConfidence = opts.MinConfidence
	}
	return &Selector{opts: opts, nextCheck: opts.FirstCheckSamples}
}

func (s *Selector) Decided() bool { return s.decided }

// Decision returns the current decision when one has been made.
func (s *Selector) Decision() (Decision, bool) { return s.decision, s.decided }

// Push adds audio to the pending buffer. It returns a decision once the
// language is resolved. The returned Decision.Audio includes samples.
func (s *Selector) Push(samples []float32) (Decision, bool) {
	if s.decided {
		return s.decision, true
	}
	if len(samples) > 0 {
		// Keep every supplied sample: when this chunk triggers the decision,
		// Stream replays the whole buffer into TinyASR. MaxSamples is a
		// decision threshold, never a reason to drop audio.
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

// Finish resolves the language with whatever audio was buffered. Short
// utterances resolved when the user stops use the same confidence rules.
func (s *Selector) Finish() (Decision, bool) {
	if s.decided {
		return s.decision, true
	}
	return s.resolve(true)
}

func (s *Selector) resolve(final bool) (Decision, bool) {
	language := s.opts.Fallback
	confidence := float32(0)
	detected := false
	if s.opts.Detector != nil && len(s.buffer) > 0 {
		prediction, err := s.opts.Detector.Detect(s.buffer)
		switch {
		case err == nil:
			lang := Normalize(prediction.Language)
			if lang == English || lang == Persian {
				if prediction.Confidence >= s.opts.MinConfidence || final && prediction.Confidence >= s.opts.LowConfidence {
					language, confidence, detected = lang, prediction.Confidence, true
				}
			}
		case errors.Is(err, ErrNoSpeech):
			// Keep waiting until the final window, then use the fallback.
		default:
			// Detector failure must not block dictation; use the fallback now.
			final = true
		}
	} else {
		final = true
	}
	if !detected && !final {
		return Decision{}, false
	}
	s.decided = true
	s.decision = Decision{Language: language, Confidence: confidence, Detected: detected, Audio: s.buffer}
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
