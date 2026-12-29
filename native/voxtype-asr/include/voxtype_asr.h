#ifndef VOXTYPE_ASR_H
#define VOXTYPE_ASR_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Return the linked TinyASR C API version. */
uint32_t voxtype_asr_version(void);

/*
 * Load uncompressed TinyASR .tzf and Silero VAD .onnx files and open exactly
 * one language session. Paths/language are borrowed during this call only.
 * On success the opaque handle owns both TinyASR objects. On failure, returns
 * NULL and writes a NUL-terminated message into error when its capacity is >0.
 */
void *voxtype_asr_open(const char *model_path, const char *vad_path,
                       const char *language, char *error, size_t error_cap);

/*
 * Push 1..320 mono float32 samples at 16 kHz, each finite and in [-1, 1]. PCM
 * is borrowed only during the call. TinyASR's object-owned JSON response is
 * copied to out, which is caller-owned and need not be NUL-terminated. Returns
 * the number of bytes copied, -1 for invalid arguments/audio, or -2 when out
 * is too small. Calls on one handle must be serialized.
 */
intptr_t voxtype_asr_push(void *handle, const float *pcm, size_t len,
                          uint8_t *out, size_t out_cap);

/* Finish a session and copy its final JSON events to the caller's out buffer. */
intptr_t voxtype_asr_finish(void *handle, uint8_t *out, size_t out_cap);

/* Free session first, then its model. A non-NULL handle must be closed once. */
void voxtype_asr_close(void *handle);

#ifdef __cplusplus
}
#endif

#endif
