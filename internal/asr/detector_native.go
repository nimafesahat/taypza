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

// nativeLanguageDetector wraps TinyASR's official tinylid_detect entry point.
// The model is loaded once and reused across dictation sessions.
type nativeLanguageDetector struct {
	mu     sync.Mutex
	handle *C.TinylidModel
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

	// Fail early with a useful error if the supplied model cannot distinguish
	// both languages supported by Taypza's Auto mode.
	foundEnglish, foundPersian := false, false
	for i, count := uint32(0), uint32(C.tinylid_num_languages(handle)); i < count; i++ {
		name := C.tinylid_language(handle, C.uint32_t(i))
		if name == nil {
			continue
		}
		switch strings.ToLower(C.GoString(name)) {
		case langselect.English:
			foundEnglish = true
		case langselect.Persian:
			foundPersian = true
		}
	}
	if !foundEnglish || !foundPersian {
		C.tinylid_free(handle)
		return fmt.Errorf("TinyASR language model %q must contain both English and Persian", modelPath)
	}

	d.handle = handle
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

	// tinylid_detect is the API explicitly intended for choosing one language
	// from a candidate set. It performs the model's own VAD + prediction +
	// restriction pipeline and returns confidence with the probability mass
	// for "other" preserved. Recomputing en/(en+fa) from tinylid_restrict
	// would discard that mass and could make ambiguous/non-English speech look
	// falsely certain.
	candidates := C.CString(langselect.English + "," + langselect.Persian)
	defer C.free(unsafe.Pointer(candidates))

	var language [32]C.char
	var confidence C.float
	result := int(C.tinylid_detect(
		d.handle,
		(*C.float)(unsafe.Pointer(&samples[0])),
		C.size_t(len(samples)),
		candidates,
		&language[0],
		C.size_t(len(language)),
		&confidence,
	))
	runtime.KeepAlive(samples)

	switch result {
	case 0:
		return langselect.Prediction{}, langselect.ErrNoSpeech
	case 1:
		// Continue below.
	default:
		return langselect.Prediction{}, errors.New("TinyASR language detector rejected its input")
	}

	code := strings.ToLower(C.GoString(&language[0]))
	if code != langselect.English && code != langselect.Persian {
		return langselect.Prediction{}, fmt.Errorf("TinyASR language detector returned unsupported language %q", code)
	}
	probability := float32(confidence)
	if math.IsNaN(float64(probability)) || math.IsInf(float64(probability), 0) || probability < 0 || probability > 1 {
		return langselect.Prediction{}, fmt.Errorf("TinyASR language detector returned invalid confidence %.4f", probability)
	}
	return langselect.Prediction{Language: code, Confidence: probability}, nil
}

func (d *nativeLanguageDetector) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle != nil {
		C.tinylid_free(d.handle)
		d.handle = nil
	}
	return nil
}

var _ LanguageDetector = (*nativeLanguageDetector)(nil)
