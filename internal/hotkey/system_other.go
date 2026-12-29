//go:build !windows

package hotkey

// NewSystem returns nil on platforms where global Win32 hotkeys are absent.
func NewSystem() Manager { return nil }
