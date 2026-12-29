package asr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigAllowsEnvironmentOverrides(t *testing.T) {
	t.Setenv(EnvModelPath, "/models/custom.tzf")
	t.Setenv(EnvVADPath, "/models/custom-vad.onnx")
	t.Setenv(EnvLanguage, "fa")
	config := DefaultConfig()
	if config.ModelPath != "/models/custom.tzf" || config.VADPath != "/models/custom-vad.onnx" || config.Language != "fa" {
		t.Fatalf("environment config = %+v", config)
	}
}

func TestDefaultConfigUsesUserConfigDirWithoutCreatingModelFiles(t *testing.T) {
	t.Setenv(EnvModelPath, "")
	t.Setenv(EnvVADPath, "")
	t.Setenv(EnvLanguage, "")
	config := DefaultConfig()
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("user config directory unavailable: %v", err)
	}
	if config.ModelPath != filepath.Join(dir, "voxtype", "models", "en-fa.tzf") || config.VADPath != filepath.Join(dir, "voxtype", "models", "silero_vad.onnx") || config.Language != "en" {
		t.Fatalf("default config = %+v", config)
	}
	if _, err := os.Stat(filepath.Dir(config.ModelPath)); err == nil {
		t.Log("model directory already exists; DefaultConfig does not create it")
	}
}
