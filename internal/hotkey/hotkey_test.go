package hotkey

import "testing"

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
