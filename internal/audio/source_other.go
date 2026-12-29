//go:build !linux && !windows

package audio

type unsupportedSource struct{}

func NewSystemSource() Source { return unsupportedSource{} }

func (unsupportedSource) Start(Config, Callbacks) error { return ErrUnsupported }
func (unsupportedSource) Stop() error                   { return nil }
