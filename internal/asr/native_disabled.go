//go:build !tinyasr || (!linux && !windows) || !cgo

package asr

import "voxtype/internal/langselect"

// NewEngine returns a clear build-time diagnostic when the native library is absent.
func NewEngine() Engine { return unavailable{} }

// NewLanguageDetector reports ErrUnavailable when the native library is absent.
func NewLanguageDetector() LanguageDetector { return unavailableDetector{} }

type unavailable struct{}

func (unavailable) Load(string, string, string) error { return ErrUnavailable }
func (unavailable) Push([]float32) ([]Event, error)   { return nil, ErrUnavailable }
func (unavailable) Finish() ([]Event, error)          { return nil, ErrUnavailable }
func (unavailable) Close() error                      { return nil }

type unavailableDetector struct{}

func (unavailableDetector) Load(string, string) error { return ErrUnavailable }
func (unavailableDetector) Detect([]float32) (langselect.Prediction, error) {
	return langselect.Prediction{}, langselect.ErrUnavailable
}
func (unavailableDetector) Close() error { return nil }
