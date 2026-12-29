package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestInstallVerifiedAndRemove(t *testing.T) {
	body := "model bytes"
	sum := sha256.Sum256([]byte(body))
	m := Manager{Dir: t.TempDir(), Client: &http.Client{Transport: testTransport{body: body}}}
	p := Package{ID: "en", URL: "https://models.invalid/en.tzf", SHA256: hex.EncodeToString(sum[:])}
	if err := m.Install(context.Background(), p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Dir + "/en.tzf"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("en"); err != nil {
		t.Fatal(err)
	}
	if len(m.List([]Package{p})) != 0 {
		t.Fatal("model still listed")
	}
}
func TestBadChecksumDoesNotInstall(t *testing.T) {
	m := Manager{Dir: t.TempDir(), Client: &http.Client{Transport: testTransport{body: "bad"}}}
	err := m.Install(context.Background(), Package{ID: "fa", URL: "https://models.invalid/fa.tzf", SHA256: "0000000000000000000000000000000000000000000000000000000000000000"}, nil)
	if err == nil {
		t.Fatal("expected checksum failure")
	}
	if len(m.List([]Package{{ID: "fa"}})) != 0 {
		t.Fatal("bad model installed")
	}
}

type testTransport struct{ body string }

func (c testTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(c.body)), ContentLength: int64(len(c.body)), Header: make(http.Header)}, nil
}
