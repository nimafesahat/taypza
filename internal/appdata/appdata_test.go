package appdata

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDirUsesTaypzaAndSupportsEnvOverrides(t *testing.T) {
	t.Setenv(EnvDataDir, "")
	t.Setenv(LegacyEnvDataDir, "")
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("user config directory unavailable: %v", err)
	}
	if want := filepath.Join(configDir, AppName); dir != want {
		t.Fatalf("Dir() = %q, want %q", dir, want)
	}

	override := filepath.Join(t.TempDir(), "custom")
	t.Setenv(EnvDataDir, override)
	if got, err := Dir(); err != nil || got != override {
		t.Fatalf("Dir() with %s = %q, %v; want %q", EnvDataDir, got, err, override)
	}
	t.Setenv(EnvDataDir, "")
	t.Setenv(LegacyEnvDataDir, override)
	if got, err := Dir(); err != nil || got != override {
		t.Fatalf("Dir() with %s = %q, %v; want %q", LegacyEnvDataDir, got, err, override)
	}
	primary := filepath.Join(t.TempDir(), "primary")
	t.Setenv(EnvDataDir, primary)
	if got, err := Dir(); err != nil || got != primary {
		t.Fatalf("Dir() with both env vars = %q, %v; want primary %q", got, err, primary)
	}
}

func TestPrepareMigratesSettingsAndModelsAndPreservesLegacy(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), "VoiceType")
	writeTestFile(t, filepath.Join(legacy, "models", "en-fa.tzf"), "model-data")
	writeTestFile(t, filepath.Join(legacy, "models", "nested", "silero_vad.onnx"), "vad-data")
	writeTestFile(t, filepath.Join(legacy, "settings.json"), `{"language":"fa"}`)
	dest := filepath.Join(t.TempDir(), "Taypza")

	report, err := Migrate(dest, []string{legacy})
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "en-fa.tzf")); got != "model-data" {
		t.Fatalf("copied model = %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "nested", "silero_vad.onnx")); got != "vad-data" {
		t.Fatalf("copied VAD = %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "settings.json")); got != `{"language":"fa"}` {
		t.Fatalf("copied settings = %q", got)
	}
	if len(report.Migrated) != 3 {
		t.Fatalf("report migrated = %v, want 3 files", report.Migrated)
	}
	// Legacy files must still be present after migration.
	if got := readTestFile(t, filepath.Join(legacy, "models", "en-fa.tzf")); got != "model-data" {
		t.Fatalf("legacy model changed: %q", got)
	}
	if got := readTestFile(t, filepath.Join(legacy, "settings.json")); got != `{"language":"fa"}` {
		t.Fatalf("legacy settings changed: %q", got)
	}
	// A second run is a no-op and does not overwrite.
	writeTestFile(t, filepath.Join(legacy, "settings.json"), `{"language":"en"}`)
	report, err = Migrate(dest, []string{legacy})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Migrated) != 0 || len(report.Skipped) != 3 {
		t.Fatalf("second report = %+v, want all skipped", report)
	}
	if got := readTestFile(t, filepath.Join(dest, "settings.json")); got != `{"language":"fa"}` {
		t.Fatalf("second run overwrote settings: %q", got)
	}
}

func TestMigrateNeverOverwritesExistingTaypzaData(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), "VoiceType")
	dest := filepath.Join(t.TempDir(), "Taypza")
	writeTestFile(t, filepath.Join(legacy, "models", "en-fa.tzf"), "legacy-model")
	writeTestFile(t, filepath.Join(legacy, "models", "extra.tzf"), "extra-model")
	writeTestFile(t, filepath.Join(legacy, "settings.json"), "legacy-settings")
	writeTestFile(t, filepath.Join(dest, "models", "en-fa.tzf"), "taypza-model")
	writeTestFile(t, filepath.Join(dest, "settings.json"), "taypza-settings")

	report, err := Migrate(dest, []string{legacy})
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "en-fa.tzf")); got != "taypza-model" {
		t.Fatalf("existing model overwritten: %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "settings.json")); got != "taypza-settings" {
		t.Fatalf("existing settings overwritten: %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "extra.tzf")); got != "extra-model" {
		t.Fatalf("missing model not migrated: %q", got)
	}
	if len(report.Migrated) != 1 {
		t.Fatalf("migrated = %v, want only extra model", report.Migrated)
	}
}

func TestMigrateUsesFirstLegacySourceAndIgnoresInterruptedTempFiles(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "VoiceType")
	second := filepath.Join(root, "voxtype")
	dest := filepath.Join(root, "Taypza")
	writeTestFile(t, filepath.Join(first, "models", "en-fa.tzf"), "first")
	writeTestFile(t, filepath.Join(second, "models", "en-fa.tzf"), "second")
	writeTestFile(t, filepath.Join(second, "models", "silero_vad.onnx"), "second-vad")
	writeTestFile(t, filepath.Join(dest, "models", ".taypza-migrate-stale"), "partial-interrupted")
	writeTestFile(t, filepath.Join(dest, "models", "en-fa.tzf.missing"), "unrelated")

	report, err := Migrate(dest, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "en-fa.tzf")); got != "first" {
		t.Fatalf("first source did not win: %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "silero_vad.onnx")); got != "second-vad" {
		t.Fatalf("missing file not filled from second source: %q", got)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", ".taypza-migrate-stale")); got != "partial-interrupted" {
		t.Fatalf("interrupted temp file was modified: %q", got)
	}
	if len(report.Migrated) != 2 {
		t.Fatalf("migrated = %v, want two files", report.Migrated)
	}
}

func TestMigrateSkipsSymlinksAndSelfDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation generally requires elevated privileges on Windows")
	}
	root := t.TempDir()
	legacy := filepath.Join(root, "VoiceType")
	dest := filepath.Join(root, "Taypza")
	writeTestFile(t, filepath.Join(legacy, "models", "real.tzf"), "real")
	outside := filepath.Join(root, "outside.tzf")
	writeTestFile(t, outside, "outside")
	if err := os.Symlink(outside, filepath.Join(legacy, "models", "linked.tzf")); err != nil {
		t.Fatal(err)
	}
	report, err := Migrate(dest, []string{legacy, dest})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "models", "linked.tzf")); !os.IsNotExist(err) {
		t.Fatalf("symlink was migrated: %v", err)
	}
	if got := readTestFile(t, filepath.Join(dest, "models", "real.tzf")); got != "real" {
		t.Fatalf("regular model = %q", got)
	}
	if len(report.Skipped) != 1 || report.Skipped[0] != "models/linked.tzf" {
		t.Fatalf("skipped = %v, want models/linked.tzf", report.Skipped)
	}
}

func TestLegacySourcesIncludeBrandAndInternalDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("XDG paths are Unix-specific")
	}
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "share"))
	sources := DefaultLegacySources()
	want := []string{
		filepath.Join(root, "config", "VoiceType"),
		filepath.Join(root, "config", "voxtype"),
		filepath.Join(root, "cache", "VoiceType"),
		filepath.Join(root, "cache", "voxtype"),
		filepath.Join(root, "share", "VoiceType"),
		filepath.Join(root, "share", "voxtype"),
	}
	for _, path := range want {
		found := false
		for _, source := range sources {
			if source == path {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("DefaultLegacySources() = %v, missing %q", sources, path)
		}
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
