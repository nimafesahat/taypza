//go:build tinyasr && windows && cgo

package asr

/*
#cgo CFLAGS: -I${SRCDIR}/../../native/voxtype-asr/include
#cgo windows,tinyasr LDFLAGS: ${SRCDIR}/../../native/voxtype-asr/target/x86_64-pc-windows-gnu/release/libvoxtype_asr.a -lkernel32 -lntdll -luserenv -lws2_32 -ldbghelp -lsynchronization
#include <stdlib.h>
#include "voxtype_asr.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"unsafe"
)

const nativeOutputCap = 64 * 1024

type tinyWord struct {
	Text  string  `json:"text"`
	Join  bool    `json:"join"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type nativeEngine struct {
	mu     sync.Mutex
	handle unsafe.Pointer
	nextID uint64 // Monotonic across recognizer reloads within one dictation session.
}

func NewEngine() Engine { return &nativeEngine{} }

func NativeVersion() uint32 { return uint32(C.voxtype_asr_version()) }

func (e *nativeEngine) Load(modelPath, vadPath, language string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle != nil {
		return errors.New("TinyASR session is already loaded")
	}
	if strings.TrimSpace(modelPath) == "" || strings.TrimSpace(vadPath) == "" || strings.TrimSpace(language) == "" {
		return errors.New("TinyASR model path, VAD path, and one language code are required")
	}
	if strings.ContainsRune(modelPath, '\x00') || strings.ContainsRune(vadPath, '\x00') || strings.ContainsRune(language, '\x00') {
		return errors.New("TinyASR paths and language cannot contain NUL bytes")
	}
	model := C.CString(modelPath)
	vad := C.CString(vadPath)
	lang := C.CString(language)
	defer C.free(unsafe.Pointer(model))
	defer C.free(unsafe.Pointer(vad))
	defer C.free(unsafe.Pointer(lang))
	var nativeError [512]C.char
	handle := C.voxtype_asr_open(model, vad, lang, &nativeError[0], C.size_t(len(nativeError)))
	if handle == nil {
		message := C.GoString(&nativeError[0])
		if message == "" {
			message = "TinyASR failed to load its model"
		}
		return errors.New(message)
	}
	e.handle = handle
	return nil
}

func (e *nativeEngine) Push(samples []float32) ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(samples) == 0 || len(samples) > maxAudioChunk {
		return nil, fmt.Errorf("invalid TinyASR chunk length %d (want 1..%d)", len(samples), maxAudioChunk)
	}
	for i, sample := range samples {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) || sample < -1 || sample > 1 {
			return nil, fmt.Errorf("invalid TinyASR sample at index %d: must be finite and in [-1, 1]", i)
		}
	}
	if e.handle == nil {
		return nil, errors.New("TinyASR session is not loaded")
	}
	return e.call(func(out *C.uint8_t, cap C.size_t) C.intptr_t {
		return C.voxtype_asr_push(e.handle, (*C.float)(unsafe.Pointer(&samples[0])), C.size_t(len(samples)), out, cap)
	})
}

func (e *nativeEngine) Finish() ([]Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle == nil {
		return nil, errors.New("TinyASR session is not loaded")
	}
	return e.call(func(out *C.uint8_t, cap C.size_t) C.intptr_t {
		return C.voxtype_asr_finish(e.handle, out, cap)
	})
}

func (e *nativeEngine) call(call func(*C.uint8_t, C.size_t) C.intptr_t) ([]Event, error) {
	output := make([]byte, nativeOutputCap)
	length := call((*C.uint8_t)(unsafe.Pointer(&output[0])), C.size_t(len(output)))
	if length < 0 {
		return nil, fmt.Errorf("TinyASR native call failed with code %d", int64(length))
	}
	output = output[:int(length)]
	var raw []struct {
		Type  string     `json:"type"`
		Words []tinyWord `json:"words"`
		Open  []tinyWord `json:"open"`
		Tail  []tinyWord `json:"tail"`
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return nil, fmt.Errorf("parse TinyASR event JSON: %w", err)
	}
	events := make([]Event, 0, len(raw))
	for _, item := range raw {
		switch item.Type {
		case "commit":
			e.nextID++
			words := make([]Word, 0, len(item.Words))
			for _, word := range item.Words {
				if word.Text == "" {
					continue
				}
				words = append(words, Word{Text: word.Text, Join: word.Join, Start: word.Start, End: word.End})
			}
			events = append(events, Event{Kind: Commit, ID: e.nextID, Text: joinWords(item.Words), Words: words})
		case "partial":
			words := make([]tinyWord, 0, len(item.Open)+len(item.Tail))
			words = append(words, item.Open...)
			words = append(words, item.Tail...)
			events = append(events, Event{Kind: Partial, Text: joinWords(words)})
		case "replace":
			// TinyPar isn't loaded in this adapter. Preserve a replacement event
			// as non-committing output so callers never overwrite committed text.
			events = append(events, Event{Kind: Replace, Text: joinWords(item.Words)})
		case "eou":
			events = append(events, Event{Kind: EndOfUtterance})
		default:
			return nil, fmt.Errorf("unknown TinyASR event type %q", item.Type)
		}
	}
	return events, nil
}

func joinWords(words []tinyWord) string {
	var result strings.Builder
	for _, word := range words {
		if word.Text == "" {
			continue
		}
		if result.Len() > 0 && !word.Join {
			result.WriteByte(' ')
		}
		result.WriteString(word.Text)
	}
	return result.String()
}

func (e *nativeEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handle != nil {
		C.voxtype_asr_close(e.handle)
		e.handle = nil
	}
	return nil
}

var _ Engine = (*nativeEngine)(nil)
