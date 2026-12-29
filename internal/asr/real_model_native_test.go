//go:build tinyasr && cgo && (linux || windows)

package asr

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"voxtype/internal/envconfig"
)

const (
	envRealTest        = "TAYPZA_TINYASR_REAL_TEST"
	legacyRealTest     = "VOXTYPE_TINYASR_REAL_TEST"
	envTestAudioDir    = "TAYPZA_TINYASR_TEST_AUDIO_DIR"
	legacyTestAudioDir = "VOXTYPE_TINYASR_TEST_AUDIO_DIR"
)

// TestRealTinyASRModel is opt-in because it needs the external official model
// files and speech fixtures. Set TAYPZA_TINYASR_REAL_TEST=1 (or legacy
// VOXTYPE_TINYASR_REAL_TEST=1) to run it.
func TestRealTinyASRModel(t *testing.T) {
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
	if len(fa) == 0 || len(en) == 0 {
		t.Fatal("speech fixtures contain no audio")
	}

	cases := []struct {
		name, language string
		audio          []float32
	}{
		{name: "Persian speech", language: "fa", audio: fa},
		{name: "English speech", language: "en", audio: en},
		{name: "speech with pauses and silence", language: "fa", audio: withPauses(fa, 800*time.Millisecond)},
		{name: "longer speech", language: "fa", audio: repeatedSpeech(fa, 5, 400*time.Millisecond)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var eventsMu sync.Mutex
			var events []Event
			firstPartial := time.Duration(-1)
			var started time.Time
			stream := NewStream(NewEngine(), Config{
				ModelPath: config.ModelPath,
				VADPath:   config.VADPath,
				Language:  test.language,
			}, func(event Event) {
				eventsMu.Lock()
				defer eventsMu.Unlock()
				if event.Kind == Partial && firstPartial < 0 {
					firstPartial = time.Since(started)
				}
				events = append(events, event)
			}, nil)
			loadStarted := time.Now()
			if err := stream.Start(); err != nil {
				t.Fatalf("load model/VAD and start %s stream: %v", test.language, err)
			}
			loadTime := time.Since(loadStarted)
			started = time.Now()
			for offset := 0; offset < len(test.audio); offset += maxAudioChunk {
				end := min(offset+maxAudioChunk, len(test.audio))
				if err := stream.Submit(test.audio[offset:end]); err != nil {
					t.Fatalf("submit samples %d:%d: %v", offset, end, err)
				}
				// Match the recorder's 20 ms chunk cadence so the bounded
				// production queue is exercised without artificial flooding.
				time.Sleep(time.Duration(end-offset) * time.Second / 16000)
			}
			stopStarted := time.Now()
			if err := stream.Stop(); err != nil {
				t.Fatalf("stop and drain real TinyASR session: %v", err)
			}
			stopLatency := time.Since(stopStarted)
			eventsMu.Lock()
			defer eventsMu.Unlock()
			partials, commits, replacements := 0, 0, 0
			var committed string
			for _, event := range events {
				switch event.Kind {
				case Partial:
					partials++
				case Commit:
					commits++
					committed += event.Text
				case Replace:
					replacements++
				}
			}
			t.Logf("load=%s first_partial=%s stop_drain=%s partials=%d commits=%d replacements=%d committed=%q", loadTime, firstPartial, stopLatency, partials, commits, replacements, committed)
			if commits == 0 || committed == "" {
				t.Fatalf("real %s speech produced no committed transcription (partials=%d replacements=%d)", test.language, partials, replacements)
			}
		})
	}
}

func readPCM16MonoWAV(path string) ([]float32, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, fmt.Errorf("%s is not a RIFF/WAVE file", path)
	}
	var sampleRate uint32
	var channels, bits, format uint16
	var pcm []byte
	for offset := 12; offset+8 <= len(data); {
		name := string(data[offset : offset+4])
		length := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start, end := offset+8, offset+8+length
		if end > len(data) {
			return nil, fmt.Errorf("truncated WAV chunk %q in %s", name, path)
		}
		switch name {
		case "fmt ":
			if length < 16 {
				return nil, fmt.Errorf("invalid WAV format chunk in %s", path)
			}
			format = binary.LittleEndian.Uint16(data[start : start+2])
			channels = binary.LittleEndian.Uint16(data[start+2 : start+4])
			sampleRate = binary.LittleEndian.Uint32(data[start+4 : start+8])
			bits = binary.LittleEndian.Uint16(data[start+14 : start+16])
		case "data":
			pcm = data[start:end]
		}
		offset = end + length%2
	}
	if format != 1 || channels != 1 || bits != 16 || sampleRate == 0 || len(pcm)%2 != 0 {
		return nil, fmt.Errorf("%s must be mono PCM16 WAV (format=%d channels=%d bits=%d rate=%d)", path, format, channels, bits, sampleRate)
	}
	out := make([]float32, len(pcm)/2)
	for i := range out {
		out[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:2*i+2]))) / 32768
	}
	if sampleRate != 16000 {
		out = resample(out, int(sampleRate), 16000)
	}
	return out, nil
}

func resample16k(input []float32) []float32 { return input }

func resample(input []float32, sourceRate, targetRate int) []float32 {
	if len(input) == 0 || sourceRate <= 0 || targetRate <= 0 {
		return nil
	}
	count := int(math.Round(float64(len(input)) * float64(targetRate) / float64(sourceRate)))
	out := make([]float32, count)
	for i := range out {
		position := float64(i) * float64(sourceRate) / float64(targetRate)
		left := min(int(position), len(input)-1)
		right := min(left+1, len(input)-1)
		fraction := float32(position - float64(left))
		out[i] = input[left]*(1-fraction) + input[right]*fraction
	}
	return out
}

func withPauses(speech []float32, pause time.Duration) []float32 {
	silence := make([]float32, int(16000*float64(pause)/float64(time.Second)))
	return append(append(append([]float32(nil), speech...), silence...), speech...)
}

func repeatedSpeech(speech []float32, count int, pause time.Duration) []float32 {
	silence := make([]float32, int(16000*float64(pause)/float64(time.Second)))
	out := make([]float32, 0, count*len(speech)+(count-1)*len(silence))
	for i := 0; i < count; i++ {
		if i > 0 {
			out = append(out, silence...)
		}
		out = append(out, speech...)
	}
	return out
}
