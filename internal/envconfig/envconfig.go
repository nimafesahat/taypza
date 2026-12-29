// Package envconfig resolves renamed environment variables while keeping the
// legacy VOXTYPE_* names working as fallbacks.
package envconfig

import (
	"os"
	"strings"
)

// Value returns the first non-empty trimmed value from primary and legacy, in
// that order. A primary value that is set to a non-empty value always wins,
// even when it disables a legacy setting (for example "0" versus "1").
func Value(primary string, legacy ...string) string {
	if strings.TrimSpace(primary) != "" {
		if value, ok := os.LookupEnv(primary); ok {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	for _, key := range legacy {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// Enabled reports whether the resolved value is exactly "1".
func Enabled(primary string, legacy ...string) bool {
	return Value(primary, legacy...) == "1"
}
