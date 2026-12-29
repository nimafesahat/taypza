//go:build !tinyasr || (!linux && !windows) || !cgo

package asr

// NewEngine returns a clear build-time diagnostic when the native library is absent.
func NewEngine() Engine { return unavailable{} }

type unavailable struct{}

func (unavailable) Load(string, string, string) error { return ErrUnavailable }
func (unavailable) Push([]float32) ([]Event, error)   { return nil, ErrUnavailable }
func (unavailable) Finish() ([]Event, error)          { return nil, ErrUnavailable }
func (unavailable) Close() error                      { return nil }
