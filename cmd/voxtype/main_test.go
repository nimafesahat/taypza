package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestEmbeddedAssetsServeMainUI(t *testing.T) {
	handler := application.BundledAssetFileServer(assets)
	tests := []struct {
		path       string
		wantBody   string
		wantStatus int
	}{
		{path: "/", wantBody: "<title>Taypza</title>", wantStatus: http.StatusOK},
		{path: "/", wantBody: `class="widget" id="widget"`, wantStatus: http.StatusOK},
		{path: "/", wantBody: `id="state">Listening</span>`, wantStatus: http.StatusOK},
		{path: "/", wantBody: `id="wave"`, wantStatus: http.StatusOK},
		{path: "/", wantBody: `data-language="auto"`, wantStatus: http.StatusOK},
		{path: "/", wantBody: `data-language="fa"`, wantStatus: http.StatusOK},
		{path: "/", wantBody: `data-language="en"`, wantStatus: http.StatusOK},
		{path: "/", wantBody: "Ctrl ⇧ Space", wantStatus: http.StatusOK},
		{path: "/app.js", wantBody: "Unable to refresh Taypza status", wantStatus: http.StatusOK},
		{path: "/app.js", wantBody: `Service.SetLanguage(language)`, wantStatus: http.StatusOK},
		{path: "/style.css", wantBody: ".widget", wantStatus: http.StatusOK},
		{path: "/style.css", wantBody: "--purple", wantStatus: http.StatusOK},
		{path: "/style.css", wantBody: "body.light", wantStatus: http.StatusOK},
		{path: "/style.css", wantBody: "@keyframes wave", wantStatus: http.StatusOK},
		{path: "/taypza-app-icon.png", wantBody: "\x89PNG\r\n\x1a\n", wantStatus: http.StatusOK},
		{path: "/taypza-symbol.svg", wantBody: "<svg", wantStatus: http.StatusOK},
		{path: "/taypza-symbol.svg", wantBody: "Taypza symbol", wantStatus: http.StatusOK},
		{path: "/bindings/voxtype/internal/app/service.js", wantBody: "export function Status()", wantStatus: http.StatusOK},
		{path: "/bindings/voxtype/internal/app/models.js", wantBody: `this["detectedLanguage"] = undefined;`, wantStatus: http.StatusOK},
		{path: "/wails/runtime.js", wantBody: "Call", wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)

			if response.Code != tt.wantStatus {
				t.Fatalf("GET %s status = %d, want %d", tt.path, response.Code, tt.wantStatus)
			}
			if !strings.Contains(response.Body.String(), tt.wantBody) {
				t.Errorf("GET %s body does not contain %q", tt.path, tt.wantBody)
			}
		})
	}
}

func TestApplicationMetadata(t *testing.T) {
	if appName != "Taypza" {
		t.Fatalf("appName = %q", appName)
	}
	if appTagline != "Speak. Type. Done." {
		t.Fatalf("appTagline = %q", appTagline)
	}
	if appDescription != "Fast, private, offline speech-to-text." {
		t.Fatalf("appDescription = %q", appDescription)
	}
	if linuxApplicationID != "com.taypza.Taypza" {
		t.Fatalf("linuxApplicationID = %q", linuxApplicationID)
	}
	icon := appIcon()
	if !bytes.HasPrefix(icon, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("embedded app icon is not a PNG (%d bytes)", len(icon))
	}
}

func TestWindowsResourceFileContainsIconAndTaypzaMetadata(t *testing.T) {
	data, err := os.ReadFile("taypza_windows_amd64.syso")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("generated Windows resources are absent; run `task syso` to validate them")
	}
	if err != nil {
		t.Fatal(err)
	}
	const (
		rtIcon      = 3
		rtGroupIcon = 14
		rtVersion   = 16
		rtManifest  = 24
	)
	types, err := resourceTypes(data)
	if err != nil {
		t.Fatalf("parse Windows resource object: %v", err)
	}
	for _, want := range []uint32{rtIcon, rtGroupIcon, rtVersion, rtManifest} {
		if _, ok := types[want]; !ok {
			t.Errorf("resource type %d missing; present types: %v", want, types)
		}
	}
	if ids := types[rtGroupIcon]; len(ids) != 1 || ids[0] != 3 {
		t.Errorf("group icon IDs = %v, want [3] for Wails window icon loading", ids)
	}
	taypzaUTF16 := make([]byte, 0, len("Taypza")*2)
	for _, unit := range utf16.Encode([]rune("Taypza")) {
		taypzaUTF16 = binary.LittleEndian.AppendUint16(taypzaUTF16, unit)
	}
	if !bytes.Contains(data, taypzaUTF16) {
		t.Error("Windows resource object does not contain Taypza version metadata")
	}
}

// resourceTypes returns resource type -> resource IDs from a COFF object's
// .rsrc section.
func resourceTypes(data []byte) (map[uint32][]uint32, error) {
	if len(data) < 20 {
		return nil, os.ErrInvalid
	}
	sectionCount := int(binary.LittleEndian.Uint16(data[2:4]))
	optionalSize := int(binary.LittleEndian.Uint16(data[16:18]))
	offset := 20 + optionalSize
	var resource []byte
	for i := 0; i < sectionCount; i++ {
		if offset+40 > len(data) {
			return nil, os.ErrInvalid
		}
		header := data[offset : offset+40]
		name := strings.TrimRight(string(header[:8]), "\x00")
		rawSize := binary.LittleEndian.Uint32(header[16:20])
		rawPtr := binary.LittleEndian.Uint32(header[20:24])
		if name == ".rsrc" {
			end := uint64(rawPtr) + uint64(rawSize)
			if end > uint64(len(data)) {
				return nil, os.ErrInvalid
			}
			resource = data[rawPtr:end]
			break
		}
		offset += 40
	}
	if len(resource) < 16 {
		return nil, os.ErrInvalid
	}
	root := resource
	named := int(binary.LittleEndian.Uint16(root[12:14]))
	ids := int(binary.LittleEndian.Uint16(root[14:16]))
	result := make(map[uint32][]uint32, named+ids)
	for i := 0; i < named+ids; i++ {
		entry := 16 + i*8
		if entry+8 > len(root) {
			return nil, os.ErrInvalid
		}
		nameOrID := binary.LittleEndian.Uint32(root[entry : entry+4])
		isDir := binary.LittleEndian.Uint32(root[entry+4 : entry+8])
		if nameOrID&0x80000000 != 0 || isDir&0x80000000 == 0 {
			continue
		}
		subdirOffset := isDir & 0x7fffffff
		if subdirOffset+16 > uint32(len(resource)) {
			return nil, os.ErrInvalid
		}
		sub := resource[subdirOffset:]
		subNamed := int(binary.LittleEndian.Uint16(sub[12:14]))
		subIDs := int(binary.LittleEndian.Uint16(sub[14:16]))
		for j := 0; j < subNamed+subIDs; j++ {
			subEntry := 16 + j*8
			if subEntry+8 > len(sub) {
				return nil, os.ErrInvalid
			}
			id := binary.LittleEndian.Uint32(sub[subEntry : subEntry+4])
			if id&0x80000000 == 0 {
				result[nameOrID] = append(result[nameOrID], id)
			}
		}
	}
	return result, nil
}
