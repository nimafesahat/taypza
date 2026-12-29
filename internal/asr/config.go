package asr

import (
	"path/filepath"

	"voxtype/internal/appdata"
	"voxtype/internal/envconfig"
	"voxtype/internal/langselect"
)

const (
	EnvModelPath = "TAYPZA_TINYASR_MODEL"
	EnvVADPath   = "TAYPZA_TINYASR_VAD"
	EnvLanguage  = "TAYPZA_TINYASR_LANGUAGE"
	EnvLidPath   = "TAYPZA_TINYLID_MODEL"

	// LegacyEnv* are the pre-rebrand variable names. They remain supported as
	// fallbacks when the TAYPZA_* equivalent is unset or empty.
	LegacyEnvModelPath = "VOXTYPE_TINYASR_MODEL"
	LegacyEnvVADPath   = "VOXTYPE_TINYASR_VAD"
	LegacyEnvLanguage  = "VOXTYPE_TINYASR_LANGUAGE"
	LegacyEnvLidPath   = "VOXTYPE_TINYLID_MODEL"
)

// Config holds the model files and the language mode for a session. Language
// is "auto" (detect Persian or English from audio), "en", or "fa".
type Config struct {
	ModelPath    string
	VADPath      string
	LidModelPath string
	Language     string

	// Detector is used only for Auto mode. AutoFallback is the language used
	// when detection has no confident result, normally the previous stable
	// language or English.
	Detector     langselect.Detector
	AutoFallback string
}

// DefaultConfig points to user-managed model files. Taypza never downloads
// models during startup; missing files are reported by Engine.Load on Start.
func DefaultConfig() Config {
	modelDir, err := appdata.ModelsDir()
	modelPath, vadPath, lidPath := "", "", ""
	if err == nil {
		modelPath = filepath.Join(modelDir, "en-fa.tzf")
		vadPath = filepath.Join(modelDir, "silero_vad.onnx")
		lidPath = filepath.Join(modelDir, "tinylid.bin")
	}
	language := langselect.Auto
	if value := envconfig.Value(EnvModelPath, LegacyEnvModelPath); value != "" {
		modelPath = value
	}
	if value := envconfig.Value(EnvVADPath, LegacyEnvVADPath); value != "" {
		vadPath = value
	}
	if value := envconfig.Value(EnvLidPath, LegacyEnvLidPath); value != "" {
		lidPath = value
	}
	if value := envconfig.Value(EnvLanguage, LegacyEnvLanguage); value != "" {
		language = langselect.Normalize(value)
	}
	return Config{ModelPath: modelPath, VADPath: vadPath, LidModelPath: lidPath, Language: language}
}
