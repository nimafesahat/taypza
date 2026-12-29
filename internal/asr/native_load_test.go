//go:build tinyasr && cgo && (linux || windows)

package asr

import (
	"os"
	"testing"
)

// TestNativeEngineLoadModel loads the real TinyASR model and VAD files directly
// through the native adapter, without the frontend, hotkeys, or microphone.
// Set VOXTYPE_TINYASR_MODEL and VOXTYPE_TINYASR_VAD (and optionally
// VOXTYPE_TINYASR_LANGUAGE, default "en").
func TestNativeEngineLoadModel(t *testing.T) {
	modelPath := os.Getenv(EnvModelPath)
	vadPath := os.Getenv(EnvVADPath)
	if modelPath == "" || vadPath == "" {
		t.Skipf("set %s and %s to load the real model", EnvModelPath, EnvVADPath)
	}
	language := os.Getenv(EnvLanguage)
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
