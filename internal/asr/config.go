package asr

import (
	"path/filepath"

	"voxtype/internal/appdata"
	"voxtype/internal/envconfig"
)

const (
	EnvModelPath = "TAYPZA_TINYASR_MODEL"
	EnvVADPath   = "TAYPZA_TINYASR_VAD"
	EnvLanguage  = "TAYPZA_TINYASR_LANGUAGE"

	// LegacyEnv* are the pre-rebrand variable names. They remain supported as
	// fallbacks when the TAYPZA_* equivalent is unset or empty.
	LegacyEnvModelPath = "VOXTYPE_TINYASR_MODEL"
	LegacyEnvVADPath   = "VOXTYPE_TINYASR_VAD"
	LegacyEnvLanguage  = "VOXTYPE_TINYASR_LANGUAGE"
)

// DefaultConfig points to user-managed model files. Taypza never downloads
// models during startup; missing files are reported by Engine.Load on Start.
func DefaultConfig() Config {
	modelDir, err := appdata.ModelsDir()
	modelPath, vadPath := "", ""
	if err == nil {
		modelPath = filepath.Join(modelDir, "en-fa.tzf")
		vadPath = filepath.Join(modelDir, "silero_vad.onnx")
	}
	language := "en"
	if value := envconfig.Value(EnvModelPath, LegacyEnvModelPath); value != "" {
		modelPath = value
	}
	if value := envconfig.Value(EnvVADPath, LegacyEnvVADPath); value != "" {
		vadPath = value
	}
	if value := envconfig.Value(EnvLanguage, LegacyEnvLanguage); value != "" {
		language = value
	}
	return Config{ModelPath: modelPath, VADPath: vadPath, Language: language}
}
