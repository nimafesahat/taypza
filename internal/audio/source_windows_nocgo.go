//go:build windows && !cgo

package audio

// Miniaudio uses cgo. Windows builds without a C toolchain keep a clear
// unsupported backend instead of unexpectedly falling through to Linux code.
type unsupportedWindowsSource struct{}

func NewSystemSource() Source { return unsupportedWindowsSource{} }

func (unsupportedWindowsSource) Start(Config, Callbacks) error { return ErrUnsupported }
func (unsupportedWindowsSource) Stop() error                   { return nil }
