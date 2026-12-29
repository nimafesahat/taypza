//go:build tinyasr && cgo && (linux || windows)

package asr

import (
	"math"
	"path/filepath"
	"testing"
)

func TestNativeLibraryVersionAndModelErrors(t *testing.T) {
	if version := NativeVersion(); version != 10 {
		t.Fatalf("TinyASR API version = %d, want pinned API version 10", version)
	}
	engine := NewEngine()
	missingModel := filepath.Join(t.TempDir(), "missing-model.tzf")
	missingVAD := filepath.Join(t.TempDir(), "missing-vad.onnx")
	if err := engine.Load(missingModel, missingVAD, "en"); err == nil {
		t.Fatal("expected missing model error")
	}
	if err := engine.Close(); err != nil {
		t.Fatalf("close after failed load: %v", err)
	}
}

func TestNativeEngineRejectsInvalidAudio(t *testing.T) {
	engine := NewEngine()
	for _, samples := range [][]float32{nil, make([]float32, maxAudioChunk+1), {2}, {float32(math.Inf(1))}} {
		if _, err := engine.Push(samples); err == nil {
			t.Fatalf("Push(%v) unexpectedly succeeded", samples)
		}
	}
}

func TestTinyASRWordJoinOutput(t *testing.T) {
	got := joinWords([]tinyWord{{Text: "Hello,"}, {Text: "world!"}, {Text: "你"}, {Text: "好", Join: true}})
	if got != "Hello, world! 你好" {
		t.Fatalf("joined TinyASR words = %q", got)
	}
}
