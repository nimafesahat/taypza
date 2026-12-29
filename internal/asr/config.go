package asr

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvModelPath = "VOXTYPE_TINYASR_MODEL"
	EnvVADPath   = "VOXTYPE_TINYASR_VAD"
	EnvLanguage  = "VOXTYPE_TINYASR_LANGUAGE"
)

// DefaultConfig points to user-managed model files. VoiceType never downloads
// models during startup; missing files are reported by Engine.Load on Start.
func DefaultConfig() Config {
	configDir, err := os.UserConfigDir()
	modelDir := ""
	if err == nil {
		modelDir = filepath.Join(configDir, "voxtype", "models")
	}
	modelPath, vadPath := "", ""
	if modelDir != "" {
		modelPath = filepath.Join(modelDir, "en-fa.tzf")
		vadPath = filepath.Join(modelDir, "silero_vad.onnx")
	}
	language := "en"
	if value := strings.TrimSpace(os.Getenv(EnvModelPath)); value != "" {
		modelPath = value
	}
	if value := strings.TrimSpace(os.Getenv(EnvVADPath)); value != "" {
		vadPath = value
	}
	if value := strings.TrimSpace(os.Getenv(EnvLanguage)); value != "" {
		language = value
	}
	return Config{ModelPath: modelPath, VADPath: vadPath, Language: language}
}
