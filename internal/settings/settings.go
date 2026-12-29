package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"voxtype/internal/appdata"
)

type Settings struct {
	Language     string `json:"language"`
	ModelID      string `json:"model_id"`
	MicrophoneID string `json:"microphone_id"`
	Hotkey       string `json:"hotkey"`
	Theme        string `json:"theme"`
	StartAtLogin bool   `json:"start_at_login"`
}

func Defaults() Settings {
	return Settings{Language: "auto", Hotkey: "Ctrl+Shift+Space", Theme: "system"}
}

// DefaultPath returns the settings file location inside Taypza's data
// directory. Legacy settings.json files are imported by appdata.Prepare.
func DefaultPath() (string, error) {
	return appdata.SettingsPath()
}

func (s Settings) Validate() error {
	if s.Language != "auto" && s.Language != "en" && s.Language != "fa" {
		return errors.New("language must be auto, en, or fa")
	}
	if s.Theme != "system" && s.Theme != "light" && s.Theme != "dark" {
		return errors.New("theme must be system, light, or dark")
	}
	if s.Hotkey == "" {
		return errors.New("hotkey cannot be empty")
	}
	return nil
}

func Load(path string) (Settings, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	s := Defaults()
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, err
	}
	return s, s.Validate()
}

func Save(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
