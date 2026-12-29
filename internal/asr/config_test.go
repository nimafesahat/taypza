package asr

import (
	"os"
	"path/filepath"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		EnvModelPath, EnvVADPath, EnvLanguage, EnvLidPath,
		LegacyEnvModelPath, LegacyEnvVADPath, LegacyEnvLanguage, LegacyEnvLidPath,
	} {
		t.Setenv(key, "")
	}
}

func TestDefaultConfigAllowsEnvironmentOverrides(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv(EnvModelPath, "/models/custom.tzf")
	t.Setenv(EnvVADPath, "/models/custom-vad.onnx")
	t.Setenv(EnvLidPath, "/models/custom-lid.bin")
	t.Setenv(EnvLanguage, "fa")
	config := DefaultConfig()
	if config.ModelPath != "/models/custom.tzf" || config.VADPath != "/models/custom-vad.onnx" || config.LidModelPath != "/models/custom-lid.bin" || config.Language != "fa" {
		t.Fatalf("environment config = %+v", config)
	}
}

func TestDefaultConfigSupportsLegacyEnvironmentAliases(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv(LegacyEnvModelPath, "/legacy/model.tzf")
	t.Setenv(LegacyEnvVADPath, "/legacy/vad.onnx")
	t.Setenv(LegacyEnvLidPath, "/legacy/lid.bin")
	t.Setenv(LegacyEnvLanguage, "fa")
	config := DefaultConfig()
	if config.ModelPath != "/legacy/model.tzf" || config.VADPath != "/legacy/vad.onnx" || config.LidModelPath != "/legacy/lid.bin" || config.Language != "fa" {
		t.Fatalf("legacy environment config = %+v", config)
	}

	t.Setenv(EnvModelPath, "/new/model.tzf")
	t.Setenv(EnvVADPath, "/new/vad.onnx")
	t.Setenv(EnvLanguage, "en")
	config = DefaultConfig()
	if config.ModelPath != "/new/model.tzf" || config.VADPath != "/new/vad.onnx" || config.Language != "en" {
		t.Fatalf("new variables must take precedence: %+v", config)
	}
}

func TestDefaultConfigUsesTaypzaDataDirWithoutCreatingModelFiles(t *testing.T) {
	clearConfigEnv(t)
	dir := filepath.Join(t.TempDir(), "Taypza")
	t.Setenv("TAYPZA_DATA_DIR", dir)
	t.Setenv("VOXTYPE_DATA_DIR", "")
	config := DefaultConfig()
	if config.ModelPath != filepath.Join(dir, "models", "en-fa.tzf") || config.VADPath != filepath.Join(dir, "models", "silero_vad.onnx") || config.LidModelPath != filepath.Join(dir, "models", "tinylid.bin") || config.Language != "auto" {
		t.Fatalf("default config = %+v", config)
	}
	if _, err := os.Stat(filepath.Dir(config.ModelPath)); !os.IsNotExist(err) {
		t.Fatalf("DefaultConfig created or found model directory: %v", err)
	}
}
