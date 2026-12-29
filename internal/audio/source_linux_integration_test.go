//go:build linux

package audio

import (
	"testing"
	"time"

	"voxtype/internal/envconfig"
)

const (
	envAudioHardwareTest       = "TAYPZA_AUDIO_HARDWARE_TEST"
	legacyEnvAudioHardwareTest = "VOXTYPE_AUDIO_HARDWARE_TEST"
)

func TestSystemCaptureHardwareSmoke(t *testing.T) {
	if !envconfig.Enabled(envAudioHardwareTest, legacyEnvAudioHardwareTest) {
		t.Skipf("set %s=1 to test a real microphone", envAudioHardwareTest)
	}

	chunks := make(chan int, 1)
	recorder := NewRecorder(NewSystemSource(), func(chunk Chunk) {
		select {
		case chunks <- len(chunk.Samples):
		default:
		}
	})
	if err := recorder.Start(); err != nil {
		t.Fatalf("start real microphone: %v", err)
	}
	defer func() {
		if err := recorder.Stop(); err != nil {
			t.Errorf("stop real microphone: %v", err)
		}
	}()

	select {
	case frames := <-chunks:
		if frames == 0 {
			t.Fatal("microphone returned an empty audio chunk")
		}
		t.Logf("captured %d mono float32 frames at %d Hz", frames, SampleRate)
	case <-time.After(3 * time.Second):
		t.Fatal("microphone started but returned no audio frames within 3 seconds")
	}
}
