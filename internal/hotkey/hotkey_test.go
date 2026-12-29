package hotkey

import "testing"

func TestDefaultConfigUsesNewNamesWithLegacyFallback(t *testing.T) {
	t.Setenv(EnvStart, "")
	t.Setenv(EnvStop, "")
	t.Setenv(LegacyEnvStart, "")
	t.Setenv(LegacyEnvStop, "")
	if got := DefaultConfig(); got.Start != "Ctrl+Shift+Space" || got.Stop != "Ctrl+Shift+F11" {
		t.Fatalf("default config = %+v", got)
	}

	t.Setenv(LegacyEnvStart, "Ctrl+Alt+S")
	t.Setenv(LegacyEnvStop, "Ctrl+Alt+X")
	if got := DefaultConfig(); got.Start != "Ctrl+Alt+S" || got.Stop != "Ctrl+Alt+X" {
		t.Fatalf("legacy alias config = %+v", got)
	}

	t.Setenv(EnvStart, "Ctrl+Shift+1")
	t.Setenv(EnvStop, "Ctrl+Shift+2")
	if got := DefaultConfig(); got.Start != "Ctrl+Shift+1" || got.Stop != "Ctrl+Shift+2" {
		t.Fatalf("new variable config = %+v", got)
	}
}

func TestShortcutParsing(t *testing.T) {
	shortcut, err := parseShortcut("ctrl + SHIFT + space")
	if err != nil {
		t.Fatal(err)
	}
	if shortcut.modifiers != modCtrl|modShift || shortcut.key != 0x20 || shortcut.canonical != "Ctrl+Shift+Space" {
		t.Fatalf("parsed shortcut = %+v", shortcut)
	}
}

func TestShortcutRejectsInvalidAndDuplicateConfigurations(t *testing.T) {
	for _, value := range []string{"Space", "Ctrl+", "Ctrl+Ctrl+A", "Ctrl+A+B", "Ctrl+F12", "Ctrl+F25", "Ctrl+NoSuchKey"} {
		if _, err := parseShortcut(value); err == nil {
			t.Errorf("parseShortcut(%q) unexpectedly succeeded", value)
		}
	}
	if _, _, err := validateConfig(Config{Start: "Ctrl+Space", Stop: "Ctrl+space"}); err == nil {
		t.Fatal("expected duplicate start and stop to fail")
	}
}
