//go:build windows && cgo

package audio

/*
#cgo windows LDFLAGS: -lole32 -luuid -lavrt -lwinmm -lksuser
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// The existing malgo/miniaudio dependency selects its WASAPI backend on
// Windows. Capture remains a Source implementation and does not import Linux
// audio services or involve the frontend.

const maxCallbackFrames = 4096

type systemSource struct {
	mu       sync.Mutex
	context  *malgo.AllocatedContext
	device   *malgo.Device
	stopping atomic.Bool
	failed   atomic.Bool
}

func NewSystemSource() Source { return &systemSource{} }

func (s *systemSource) Start(config Config, callbacks Callbacks) error {
	if config.SampleRate != SampleRate || config.Channels != Channels || config.FramesPerChunk <= 0 {
		return fmt.Errorf("unsupported capture format: %+v", config)
	}
	if config.FramesPerChunk > maxCallbackFrames {
		return fmt.Errorf("capture chunk size %d exceeds limit %d", config.FramesPerChunk, maxCallbackFrames)
	}

	s.mu.Lock()
	if s.device != nil || s.context != nil {
		s.mu.Unlock()
		return errors.New("microphone source is already initialized")
	}
	s.stopping.Store(false)
	s.failed.Store(false)
	s.mu.Unlock()

	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return fmt.Errorf("initialize Linux audio backend: %w", err)
	}

	deviceConfig := malgo.DefaultDeviceConfig(malgo.Capture)
	deviceConfig.Capture.Format = malgo.FormatF32
	deviceConfig.Capture.Channels = uint32(config.Channels)
	deviceConfig.SampleRate = uint32(config.SampleRate)
	deviceConfig.PeriodSizeInFrames = uint32(config.FramesPerChunk)
	deviceConfig.PerformanceProfile = malgo.LowLatency

	device, err := malgo.InitDevice(ctx.Context, deviceConfig, malgo.DeviceCallbacks{
		Data: func(_, input []byte, frames uint32) {
			if s.failed.Load() {
				return
			}
			if frames == 0 || frames > maxCallbackFrames || len(input) < int(frames)*4 {
				s.reportError(callbacks, errors.New("microphone returned an invalid or oversized audio buffer"))
				return
			}
			if callbacks.Chunk != nil {
				for offset := 0; offset < int(frames); offset += config.FramesPerChunk {
					count := config.FramesPerChunk
					if remaining := int(frames) - offset; remaining < count {
						count = remaining
					}
					start := offset * 4
					samples := unsafe.Slice((*float32)(unsafe.Pointer(&input[start])), count)
					callbacks.Chunk(Chunk{SampleRate: config.SampleRate, Samples: samples})
				}
			}
		},
		Stop: func() {
			if !s.stopping.Load() {
				s.reportError(callbacks, ErrDeviceStopped)
			}
		},
	})
	if err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		return fmt.Errorf("open default microphone: %w", err)
	}

	s.mu.Lock()
	s.context = ctx
	s.device = device
	s.mu.Unlock()

	if err := device.Start(); err != nil {
		_ = s.Stop()
		return fmt.Errorf("start microphone device: %w", err)
	}
	return nil
}

func (s *systemSource) Stop() error {
	s.mu.Lock()
	device, ctx := s.device, s.context
	s.stopping.Store(true)
	s.device = nil
	s.context = nil
	s.mu.Unlock()
	if device == nil && ctx == nil {
		return nil
	}

	var stopErr error
	if device != nil {
		stopErr = device.Stop()
		device.Uninit()
	}
	var contextErr error
	if ctx != nil {
		contextErr = ctx.Uninit()
		ctx.Free()
	}
	s.stopping.Store(false)
	return errors.Join(stopErr, contextErr)
}

func (s *systemSource) reportError(callbacks Callbacks, err error) {
	if s.failed.CompareAndSwap(false, true) && callbacks.Error != nil {
		callbacks.Error(err)
	}
}
