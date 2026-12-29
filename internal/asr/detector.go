package asr

import "voxtype/internal/langselect"

// LanguageDetector identifies the spoken language from buffered audio. The
// native implementation uses TinyASR's bundled tinylid model; other builds
// return ErrUnavailable.
type LanguageDetector interface {
	Load(modelPath, vadPath string) error
	Detect(samples []float32) (langselect.Prediction, error)
	Close() error
}
