package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type Package struct{ ID, Language, Name, URL, SHA256 string }
type Manager struct {
	Dir    string
	Client *http.Client
}

func (m Manager) List(catalog []Package) []Package {
	installed := make([]Package, 0)
	for _, p := range catalog {
		if _, err := os.Stat(filepath.Join(m.Dir, p.ID+".tzf")); err == nil {
			installed = append(installed, p)
		}
	}
	return installed
}

// Install downloads to a temporary file, verifies SHA-256, then atomically moves it.
func (m Manager) Install(ctx context.Context, p Package, progress func(int64, int64)) error {
	if p.ID == "" || strings.ContainsAny(p.ID, `/\\`) || p.URL == "" {
		return errors.New("invalid model package")
	}
	if len(p.SHA256) != 64 {
		return errors.New("model package requires a SHA-256 digest")
	}
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("model download returned %s", resp.Status)
	}
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.Dir, ".download-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	h := sha256.New()
	reader := io.TeeReader(resp.Body, h)
	buf := make([]byte, 64*1024)
	var written int64
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			wn, werr := tmp.Write(buf[:n])
			written += int64(wn)
			if werr != nil {
				tmp.Close()
				return werr
			}
			if progress != nil {
				progress(written, resp.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			tmp.Close()
			return readErr
		}
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, p.SHA256) {
		return fmt.Errorf("model checksum mismatch: got %s", got)
	}
	return os.Rename(name, filepath.Join(m.Dir, p.ID+".tzf"))
}

func (m Manager) Remove(id string) error {
	if id == "" || strings.ContainsAny(id, `/\\`) {
		return errors.New("invalid model ID")
	}
	err := os.Remove(filepath.Join(m.Dir, id+".tzf"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
