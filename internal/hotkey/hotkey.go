// Package hotkey defines global dictation shortcuts independently of Wails.
package hotkey

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"voxtype/internal/envconfig"
)

type Action string

const (
	Start Action = "start"
	Stop  Action = "stop"
)

const (
	EnvStart       = "TAYPZA_START_HOTKEY"
	EnvStop        = "TAYPZA_STOP_HOTKEY"
	LegacyEnvStart = "VOXTYPE_START_HOTKEY"
	LegacyEnvStop  = "VOXTYPE_STOP_HOTKEY"
)

type Config struct {
	Start string
	Stop  string
}

type Handler func(Action)

// Manager owns global shortcut registrations until Close returns.
type Manager interface {
	Start(Config, Handler) error
	Close() error
}

func DefaultConfig() Config {
	start := envconfig.Value(EnvStart, LegacyEnvStart)
	if start == "" {
		start = "Ctrl+Shift+Space"
	}
	stop := envconfig.Value(EnvStop, LegacyEnvStop)
	if stop == "" {
		stop = "Ctrl+Shift+F11"
	}
	return Config{Start: start, Stop: stop}
}

type parsedShortcut struct {
	modifiers uint32
	key       uint32
	canonical string
}

const (
	modAlt   uint32 = 0x0001
	modCtrl  uint32 = 0x0002
	modShift uint32 = 0x0004
	modWin   uint32 = 0x0008
)

func parseShortcut(value string) (parsedShortcut, error) {
	var result parsedShortcut
	parts := strings.Split(value, "+")
	if len(parts) < 2 {
		return result, errors.New("shortcut must include a modifier and a key")
	}
	seen := make(map[string]bool, len(parts))
	canonical := make([]string, 0, len(parts))
	for i, raw := range parts {
		part := strings.ToLower(strings.TrimSpace(raw))
		if part == "" || seen[part] {
			return result, fmt.Errorf("invalid or duplicate shortcut component %q", raw)
		}
		seen[part] = true
		switch part {
		case "ctrl", "control":
			if result.modifiers&modCtrl != 0 {
				return result, errors.New("shortcut repeats Ctrl")
			}
			result.modifiers |= modCtrl
			canonical = append(canonical, "Ctrl")
		case "alt":
			if result.modifiers&modAlt != 0 {
				return result, errors.New("shortcut repeats Alt")
			}
			result.modifiers |= modAlt
			canonical = append(canonical, "Alt")
		case "shift":
			if result.modifiers&modShift != 0 {
				return result, errors.New("shortcut repeats Shift")
			}
			result.modifiers |= modShift
			canonical = append(canonical, "Shift")
		case "win", "windows":
			if result.modifiers&modWin != 0 {
				return result, errors.New("shortcut repeats Win")
			}
			result.modifiers |= modWin
			canonical = append(canonical, "Win")
		default:
			if i != len(parts)-1 || result.key != 0 {
				return result, fmt.Errorf("shortcut key %q must be the final component", raw)
			}
			key, label, err := parseKey(part)
			if err != nil {
				return result, err
			}
			result.key = key
			canonical = append(canonical, label)
		}
	}
	if result.modifiers == 0 || result.key == 0 {
		return result, errors.New("shortcut needs at least one modifier and exactly one key")
	}
	result.canonical = strings.Join(canonical, "+")
	return result, nil
}

func parseKey(value string) (uint32, string, error) {
	if len(value) == 1 {
		ch := value[0]
		if ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' {
			return uint32(strings.ToUpper(value)[0]), strings.ToUpper(value), nil
		}
	}
	switch value {
	case "space":
		return 0x20, "Space", nil
	case "escape", "esc":
		return 0x1b, "Escape", nil
	case "enter", "return":
		return 0x0d, "Enter", nil
	case "tab":
		return 0x09, "Tab", nil
	}
	if strings.HasPrefix(value, "f") {
		if n, err := strconv.Atoi(strings.TrimPrefix(value, "f")); err == nil && n >= 1 && n <= 24 {
			if n == 12 {
				return 0, "", errors.New("F12 is reserved by Windows for debugger use")
			}
			return uint32(0x70 + n - 1), "F" + strconv.Itoa(n), nil
		}
	}
	return 0, "", fmt.Errorf("unsupported shortcut key %q", value)
}

func validateConfig(config Config) (parsedShortcut, parsedShortcut, error) {
	start, err := parseShortcut(config.Start)
	if err != nil {
		return parsedShortcut{}, parsedShortcut{}, fmt.Errorf("start shortcut: %w", err)
	}
	stop, err := parseShortcut(config.Stop)
	if err != nil {
		return parsedShortcut{}, parsedShortcut{}, fmt.Errorf("stop shortcut: %w", err)
	}
	if start.modifiers == stop.modifiers && start.key == stop.key {
		return parsedShortcut{}, parsedShortcut{}, errors.New("start and stop shortcuts must be different")
	}
	return start, stop, nil
}
