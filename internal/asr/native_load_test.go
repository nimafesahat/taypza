//go:build tinyasr && cgo && (linux || windows)

package asr

import (
	"testing"

	"voxtype/internal/envconfig"
)

// TestNativeEngineLoadModel loads the real TinyASR model and VAD files directly
// through the native adapter, without the frontend, hotkeys, or microphone.
// Set TAYPZA_TINYASR_MODEL and TAYPZA_TINYASR_VAD (legacy VOXTYPE_* aliases are
// also accepted, and optionally TAYPZA_TINYASR_LANGUAGE, default "en").
func TestNativeEngineLoadModel(t *testing.T) {
	modelPath := envconfig.Value(EnvModelPath, LegacyEnvModelPath)
	vadPath := envconfig.Value(EnvVADPath, LegacyEnvVADPath)
	if modelPath == "" || vadPath == "" {
		t.Skipf("set %s and %s to load the real model", EnvModelPath, EnvVADPath)
	}
	language := envconfig.Value(EnvLanguage, LegacyEnvLanguage)
	if language == "" {
		language = "en"
	}
	engine := NewEngine()
	if err := engine.Load(modelPath, vadPath, language); err != nil {
		t.Fatalf("load model %q, vad %q, language %q: %v", modelPath, vadPath, language, err)
	}
	if err := engine.Close(); err != nil {
		t.Fatalf("close engine: %v", err)
	}
}
