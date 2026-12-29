//go:build !windows

package injection

// NewSystemInjector leaves existing non-Windows dictation behavior unchanged.
func NewSystemInjector() Injector { return nil }
