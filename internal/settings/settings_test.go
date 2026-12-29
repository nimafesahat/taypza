package settings

import "testing"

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
