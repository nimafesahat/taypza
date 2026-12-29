//go:build tinyasr && cgo && (linux || windows)

package asr

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"voxtype/internal/envconfig"
	"voxtype/internal/langselect"
)

// TestRealTinyASRLanguageDetection is opt-in and uses the real tinylid model
// plus the same fa.wav/en.wav fixtures as TestRealTinyASRModel.
func TestRealTinyASRLanguageDetection(t *testing.T) {
	if !envconfig.Enabled(envRealTest, legacyRealTest) {
		t.Skipf("set %s=1 to run real-model language detection", envRealTest)
	}
	config := DefaultConfig()
	base := envconfig.Value(envTestAudioDir, legacyTestAudioDir)
	if base == "" {
		t.Fatalf("%s must contain fa.wav and en.wav", envTestAudioDir)
	}
	fa, err := readPCM16MonoWAV(filepath.Join(base, "fa.wav"))
	if err != nil {
		t.Fatal(err)
	}
	en, err := readPCM16MonoWAV(filepath.Join(base, "en.wav"))
	if err != nil {
		t.Fatal(err)
	}
	fa = resample16k(fa)
	en = resample16k(en)

	detector := NewLanguageDetector()
	started := time.Now()
	if err := detector.Load(config.LidModelPath, config.VADPath); err != nil {
		t.Fatalf("load language detector: %v", err)
	}
	t.Logf("tinylid load=%s", time.Since(started))
	defer detector.Close()

	cases := []struct {
		name  string
		want  string
		audio []float32
	}{
		{name: "Persian short", want: "fa", audio: fa},
		{name: "English short", want: "en", audio: en},
		{name: "Persian longer with pauses", want: "fa", audio: repeatedSpeech(fa, 4, 350*time.Millisecond)},
		{name: "English longer", want: "en", audio: repeatedSpeech(en, 4, 350*time.Millisecond)},
		{name: "Trimmed short Persian", want: "fa", audio: trimForDetection(fa, 900)},
		{name: "Trimmed short English", want: "en", audio: trimForDetection(en, 900)},
		{name: "Persian with low noise", want: "fa", audio: withLowNoise(fa)},
		{name: "English with low noise", want: "en", audio: withLowNoise(en)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			for _, bufferLength := range []int{len(test.audio), min(len(test.audio), 12800)} {
				samples := test.audio[:bufferLength]
				started := time.Now()
				prediction, err := detector.Detect(samples)
				latency := time.Since(started)
				if err != nil {
					t.Fatalf("Detect(%d samples): %v", len(samples), err)
				}
				t.Logf("samples=%d (%.2fs) language=%s confidence=%.3f latency=%s", len(samples), float64(len(samples))/16000, prediction.Language, prediction.Confidence, latency)
				if prediction.Language != test.want {
					t.Errorf("language = %q, want %q (confidence %.3f)", prediction.Language, test.want, prediction.Confidence)
				}
			}
			t.Run("selector", func(t *testing.T) {
				selector := langselect.NewSelector(langselect.Options{Detector: detector})
				var decision langselect.Decision
				for offset := 0; offset < len(test.audio); offset += maxAudioChunk {
					end := min(offset+maxAudioChunk, len(test.audio))
					if next, ok := selector.Push(test.audio[offset:end]); ok {
						decision = next
						break
					}
				}
				if !selector.Decided() {
					decision, _ = selector.Finish()
				}
				if decision.Language != test.want || !decision.Detected {
					t.Errorf("selector decision = %+v, want %q", decision, test.want)
				}
				if len(decision.Audio) == 0 {
					t.Error("selector did not preserve buffered audio")
				}
			})
		})
	}
}

func TestRealTinyASRAutoLanguage(t *testing.T) {
	if !envconfig.Enabled(envRealTest, legacyRealTest) {
		t.Skipf("set %s=1 to run real-model inference", envRealTest)
	}
	config := DefaultConfig()
	base := envconfig.Value(envTestAudioDir, legacyTestAudioDir)
	if base == "" {
		t.Fatalf("%s must contain fa.wav and en.wav", envTestAudioDir)
	}
	fa, err := readPCM16MonoWAV(filepath.Join(base, "fa.wav"))
	if err != nil {
		t.Fatal(err)
	}
	en, err := readPCM16MonoWAV(filepath.Join(base, "en.wav"))
	if err != nil {
		t.Fatal(err)
	}
	fa = resample16k(fa)
	en = resample16k(en)

	detector := NewLanguageDetector()
	if err := detector.Load(config.LidModelPath, config.VADPath); err != nil {
		t.Fatalf("load language detector: %v", err)
	}
	defer detector.Close()

	for _, test := range []struct {
		name, want string
		audio      []float32
	}{
		{name: "Auto detects Persian", want: "fa", audio: fa},
		{name: "Auto detects English", want: "en", audio: en},
	} {
		t.Run(test.name, func(t *testing.T) {
			var eventsMu sync.Mutex
			var events []Event
			stream := NewStream(NewEngine(), Config{
				ModelPath: config.ModelPath,
				VADPath:   config.VADPath,
				Language:  langselect.Auto,
				Detector:  detector,
			}, func(event Event) {
				eventsMu.Lock()
				events = append(events, event)
				eventsMu.Unlock()
			}, nil)
			if err := stream.Start(); err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			for offset := 0; offset < len(test.audio); offset += maxAudioChunk {
				end := min(offset+maxAudioChunk, len(test.audio))
				if err := stream.Submit(test.audio[offset:end]); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Duration(end-offset) * time.Second / 16000)
			}
			if err := stream.Stop(); err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(started)
			eventsMu.Lock()
			defer eventsMu.Unlock()
			selected := ""
			committed := ""
			for _, event := range events {
				if event.Kind == Language {
					selected = event.Text
				}
				if event.Kind == Commit {
					committed += event.Text
				}
			}
			t.Logf("selected=%q committed=%q elapsed=%s", selected, committed, elapsed)
			if selected != test.want {
				t.Fatalf("auto-selected language = %q, want %q", selected, test.want)
			}
			if committed == "" {
				t.Fatalf("auto-language session produced no committed text")
			}
		})
	}
}

func trimForDetection(audio []float32, milliseconds int) []float32 {
	count := min(len(audio), 16000*milliseconds/1000)
	return audio[:count]
}

func withLowNoise(audio []float32) []float32 {
	out := append([]float32(nil), audio...)
	var state uint32 = 123456789
	for i := range out {
		state = state*1664525 + 1013904223
		noise := (float32(state>>8)/float32(1<<24) - 0.5) * 0.02 // about -34 dB noise
		out[i] += noise
	}
	return out
}

var _ = langselect.English
