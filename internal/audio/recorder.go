// Package audio provides microphone capture without depending on Wails or a UI.
package audio

import (
	"errors"
	"fmt"
	"math"
	"sync"
)

const (
	SampleRate     = 16000
	Channels       = 1
	FramesPerChunk = 320 // 20 ms at 16 kHz.
)

var (
	ErrAlreadyRecording = errors.New("audio capture is already recording")
	ErrNotRecording     = errors.New("audio capture is not active")
	ErrBusy             = errors.New("audio capture operation is in progress")
	ErrDeviceStopped    = errors.New("microphone device stopped unexpectedly")
	ErrUnsupported      = errors.New("microphone capture is not supported on this platform")
)

type State string

const (
	Idle      State = "idle"
	Starting  State = "starting"
	Recording State = "recording"
	Stopping  State = "stopping"
	Error     State = "error"
)

type Config struct {
	SampleRate     int
	Channels       int
	FramesPerChunk int
}

func DefaultConfig() Config {
	return Config{SampleRate: SampleRate, Channels: Channels, FramesPerChunk: FramesPerChunk}
}

// Chunk samples are valid only until the source's callback returns. Sinks must
// consume them promptly and must copy them if they need to retain them.
type Chunk struct {
	SampleRate int
	Samples    []float32
}

type Sink func(Chunk)

type Callbacks struct {
	Chunk func(Chunk)
	Error func(error)
}

// Source is a platform capture device. Implementations must not retain audio
// buffers beyond the callback and should report asynchronous failures through
// Callbacks.Error.
type Source interface {
	Start(Config, Callbacks) error
	Stop() error
}

type Status struct {
	State      State  `json:"state"`
	Error      string `json:"error,omitempty"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
}

type Recorder struct {
	opMu   sync.Mutex
	mu     sync.RWMutex
	source Source
	sink   Sink
	status Status
}

func NewRecorder(source Source, sink Sink) *Recorder {
	config := DefaultConfig()
	return &Recorder{
		source: source,
		sink:   sink,
		status: Status{State: Idle, SampleRate: config.SampleRate, Channels: config.Channels},
	}
}

func (r *Recorder) Status() Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.status
}

func (r *Recorder) Start() error {
	r.opMu.Lock()
	defer r.opMu.Unlock()

	r.mu.Lock()
	previous := r.status.State
	switch previous {
	case Recording:
		r.mu.Unlock()
		return ErrAlreadyRecording
	case Starting, Stopping:
		r.mu.Unlock()
		return ErrBusy
	}
	r.status.State = Starting
	r.status.Error = ""
	r.mu.Unlock()

	if r.source == nil {
		return r.fail(ErrUnsupported)
	}
	if previous == Error {
		if err := r.source.Stop(); err != nil {
			return r.fail(fmt.Errorf("clean up failed capture: %w", err))
		}
	}

	callbacks := Callbacks{
		Chunk: func(chunk Chunk) {
			clampFiniteSamples(chunk.Samples)
			if r.sink != nil {
				r.sink(chunk)
			}
		},
		Error: func(err error) {
			if err != nil {
				r.fail(err)
			}
		},
	}
	if err := r.source.Start(DefaultConfig(), callbacks); err != nil {
		return r.fail(fmt.Errorf("start microphone capture: %w", err))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.State == Error {
		return errors.New(r.status.Error)
	}
	if r.status.State != Starting {
		return ErrBusy
	}
	r.status.State = Recording
	return nil
}

func (r *Recorder) Stop() error {
	r.opMu.Lock()
	defer r.opMu.Unlock()

	r.mu.Lock()
	if r.status.State == Idle {
		r.mu.Unlock()
		return ErrNotRecording
	}
	r.status.State = Stopping
	r.mu.Unlock()

	if r.source == nil {
		return r.fail(ErrUnsupported)
	}
	if err := r.source.Stop(); err != nil {
		return r.fail(fmt.Errorf("stop microphone capture: %w", err))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.State == Error {
		return errors.New(r.status.Error)
	}
	r.status.State = Idle
	r.status.Error = ""
	return nil
}

func (r *Recorder) fail(err error) error {
	r.mu.Lock()
	r.status.State = Error
	r.status.Error = err.Error()
	r.mu.Unlock()
	return err
}

// clampFiniteSamples keeps normalized float capture inside [-1, 1]. Device
// format conversion and resampling can overshoot slightly; non-finite values
// are left untouched so recognition still rejects corrupt audio.
func clampFiniteSamples(samples []float32) {
	for i, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		if sample > 1 {
			samples[i] = 1
		} else if sample < -1 {
			samples[i] = -1
		}
	}
}
