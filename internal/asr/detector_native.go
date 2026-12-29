//go:build tinyasr && cgo && (linux || windows)

package asr

/*
#cgo CFLAGS: -I${SRCDIR}/../../native/tinyasr/include
#include <stdlib.h>
#include "tinylid.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"voxtype/internal/langselect"
)

// nativeLanguageDetector wraps TinyASR's embedded tinylid C API. The tinylid
// model is loaded once and reused across sessions; it is immutable after load.
type nativeLanguageDetector struct {
	mu         sync.Mutex
	handle     *C.TinylidModel
	enIndex    int
	faIndex    int
	probs      []C.float
	restricted []C.float
	speech     []float32
}

func NewLanguageDetector() LanguageDetector { return &nativeLanguageDetector{} }

func (d *nativeLanguageDetector) Load(modelPath, vadPath string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle != nil {
		return errors.New("language detection model is already loaded")
	}
	if strings.TrimSpace(modelPath) == "" || strings.TrimSpace(vadPath) == "" {
		return errors.New("language model path and VAD path are required")
	}
	if strings.ContainsRune(modelPath, '\x00') || strings.ContainsRune(vadPath, '\x00') {
		return errors.New("language model paths cannot contain NUL bytes")
	}
	modelBytes, err := os.ReadFile(modelPath)
	if err != nil {
		return fmt.Errorf("read language model: %w", err)
	}
	vadBytes, err := os.ReadFile(vadPath)
	if err != nil {
		return fmt.Errorf("read VAD model: %w", err)
	}
	if len(modelBytes) == 0 || len(vadBytes) == 0 {
		return errors.New("language model or VAD file is empty")
	}
	modelPtr := C.CBytes(modelBytes)
	defer C.free(modelPtr)
	vadPtr := C.CBytes(vadBytes)
	defer C.free(vadPtr)
	handle := C.tinylid_load((*C.uint8_t)(modelPtr), C.size_t(len(modelBytes)))
	if handle == nil {
		return fmt.Errorf("TinyASR language model %q is not a valid tinylid file", modelPath)
	}
	if C.tinylid_set_vad(handle, (*C.uint8_t)(vadPtr), C.size_t(len(vadBytes))) != 0 {
		C.tinylid_free(handle)
		return fmt.Errorf("TinyASR language model could not load VAD %q", vadPath)
	}
	numLanguages := int(C.tinylid_num_languages(handle))
	enIndex, faIndex := -1, -1
	for i := 0; i < numLanguages; i++ {
		code := strings.ToLower(C.GoString(C.tinylid_language(handle, C.uint32_t(i))))
		switch code {
		case langselect.English:
			enIndex = i
		case langselect.Persian:
			faIndex = i
		}
	}
	if enIndex < 0 || faIndex < 0 {
		C.tinylid_free(handle)
		return fmt.Errorf("TinyASR language model %q does not include English and Persian", modelPath)
	}
	d.handle = handle
	d.enIndex, d.faIndex = enIndex, faIndex
	d.probs = make([]C.float, numLanguages)
	d.restricted = make([]C.float, numLanguages)
	d.speech = nil
	return nil
}

func (d *nativeLanguageDetector) Detect(samples []float32) (langselect.Prediction, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle == nil {
		return langselect.Prediction{}, langselect.ErrUnavailable
	}
	if len(samples) == 0 {
		return langselect.Prediction{}, langselect.ErrNoSpeech
	}
	for i, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) || sample < -1 || sample > 1 {
			return langselect.Prediction{}, fmt.Errorf("invalid audio sample at index %d for language detection", i)
		}
	}
	if cap(d.speech) < len(samples) {
		d.speech = make([]float32, len(samples))
	}
	speech := d.speech[:len(samples)]
	speechLen := int(C.tinylid_speech(
		d.handle,
		(*C.float)(unsafe.Pointer(&samples[0])),
		C.size_t(len(samples)),
		(*C.float)(unsafe.Pointer(&speech[0])),
	))
	runtime.KeepAlive(samples)
	if speechLen <= 0 {
		return langselect.Prediction{}, langselect.ErrNoSpeech
	}
	if C.tinylid_predict(
		d.handle,
		(*C.float)(unsafe.Pointer(&speech[0])),
		C.size_t(speechLen),
		langselectSampleRate,
		0, // Fast mode: only the real speech, cheaper for short buffers.
		&d.probs[0],
	) != 0 {
		return langselect.Prediction{}, errors.New("TinyASR language model prediction failed")
	}
	candidates := C.CString(langselect.English + "," + langselect.Persian)
	defer C.free(unsafe.Pointer(candidates))
	if C.tinylid_restrict(d.handle, &d.probs[0], candidates, &d.restricted[0]) != 0 {
		return langselect.Prediction{}, errors.New("TinyASR language model restriction failed")
	}
	runtime.KeepAlive(speech)
	en := float32(d.restricted[d.enIndex])
	fa := float32(d.restricted[d.faIndex])
	total := en + fa
	if total <= 0 {
		return langselect.Prediction{}, langselect.ErrNoSpeech
	}
	if fa > en {
		return langselect.Prediction{Language: langselect.Persian, Confidence: fa / total}, nil
	}
	return langselect.Prediction{Language: langselect.English, Confidence: en / total}, nil
}

func (d *nativeLanguageDetector) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle != nil {
		C.tinylid_free(d.handle)
		d.handle = nil
	}
	d.probs, d.restricted, d.speech = nil, nil, nil
	return nil
}

const langselectSampleRate = C.uint32_t(16000)

var _ LanguageDetector = (*nativeLanguageDetector)(nil)
