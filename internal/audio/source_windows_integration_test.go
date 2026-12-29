//go:build windows && cgo

package audio

import (
	"os"
	"testing"
	"time"
)

func TestSystemCaptureWASAPIHardwareSmoke(t *testing.T) {
	if os.Getenv("VOXTYPE_AUDIO_HARDWARE_TEST") != "1" {
		t.Skip("set VOXTYPE_AUDIO_HARDWARE_TEST=1 to test a real Windows microphone")
	}
	chunks := make(chan int, 1)
	recorder := NewRecorder(NewSystemSource(), func(chunk Chunk) {
		select {
		case chunks <- len(chunk.Samples):
		default:
		}
	})
	if err := recorder.Start(); err != nil {
		t.Fatalf("start WASAPI microphone: %v", err)
	}
	defer func() {
		if err := recorder.Stop(); err != nil {
			t.Errorf("stop WASAPI microphone: %v", err)
		}
	}()
	select {
	case frames := <-chunks:
		if frames != FramesPerChunk {
			t.Fatalf("captured %d frames, want %d", frames, FramesPerChunk)
		}
		t.Logf("captured %d mono float32 frames at %d Hz", frames, SampleRate)
	case <-time.After(3 * time.Second):
		t.Fatal("WASAPI started but returned no microphone frames within 3 seconds")
	}
}
