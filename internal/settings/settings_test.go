package settings

import (
	"path/filepath"
	"testing"
)

func TestDefaultPathUsesTaypzaDataDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TAYPZA_DATA_DIR", dir)
	t.Setenv("VOXTYPE_DATA_DIR", "")
	path, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "settings.json"); path != want {
		t.Fatalf("DefaultPath() = %q, want %q", path, want)
	}
}

func TestDefaultsUseAutoLanguage(t *testing.T) {
	if got := Defaults().Language; got != "auto" {
		t.Fatalf("default language = %q, want auto", got)
	}
}

func TestSaveLoadAndValidation(t *testing.T) {
	p := t.TempDir() + "/config/settings.json"
	s := Defaults()
	s.Language = "fa"
	if err := Save(p, s); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != s {
		t.Fatalf("got %+v want %+v", got, s)
	}
	s.Language = "xx"
	if err := Save(p, s); err == nil {
		t.Fatal("expected invalid language error")
	}
}
