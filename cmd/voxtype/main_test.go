package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestEmbeddedAssetsServeMainUI(t *testing.T) {
	handler := application.BundledAssetFileServer(assets)
	tests := []struct {
		path       string
		wantBody   string
		wantStatus int
	}{
		{path: "/", wantBody: "<title>VoiceType</title>", wantStatus: http.StatusOK},
		{path: "/app.js", wantBody: "Start microphone", wantStatus: http.StatusOK},
		{path: "/style.css", wantBody: ".shell", wantStatus: http.StatusOK},
		{path: "/bindings/voxtype/internal/app/service.js", wantBody: "export function Status()", wantStatus: http.StatusOK},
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
