#![deny(unsafe_op_in_unsafe_fn)]

use std::ffi::{CStr, c_char, c_float, c_void};
use std::ptr;
use tinyasr as upstream;

// Keep TinyASR opaque objects inside Rust. Their exact signatures and
// lifetimes follow the pinned upstream include/tinyasr.h C API.
unsafe extern "C" {
    fn tinyasr_version() -> u32;
    fn tinyasr_load_file(
        asr_path: *const c_char,
        vad_path: *const c_char,
        err: *mut c_char,
        err_len: usize,
    ) -> *mut c_void;
    fn tinyasr_lang_count(models: *const c_void) -> u32;
    fn tinyasr_lang(models: *const c_void, index: u32) -> *const c_char;
    fn tinyasr_session_new(
        models: *const c_void,
        language: *const c_char,
        clock: Option<unsafe extern "C" fn() -> f64>,
        beam: u32,
        low_cpu: i32,
        err: *mut c_char,
        err_len: usize,
    ) -> *mut c_void;
    fn tinyasr_session_push(session: *mut c_void, pcm: *const c_float, len: usize)
    -> *const c_char;
    fn tinyasr_session_finish(session: *mut c_void) -> *const c_char;
    fn tinyasr_session_free(session: *mut c_void);
    fn tinyasr_free(models: *mut c_void);
}

const ERROR_CAP: usize = 512;
const INVALID_ARGUMENT: isize = -1;
const OUTPUT_TOO_SMALL: isize = -2;

fn valid_audio(samples: &[f32]) -> bool {
    !samples.is_empty()
        && samples.len() <= 320
        && samples
            .iter()
            .all(|sample| sample.is_finite() && (-1.0..=1.0).contains(sample))
}

struct Handle {
    models: *mut c_void,
    session: *mut c_void,
}

fn write_error(dst: *mut c_char, cap: usize, message: &str) {
    if dst.is_null() || cap == 0 {
        return;
    }
    let bytes = message.as_bytes();
    let count = bytes.len().min(cap - 1);
    // SAFETY: caller provides a writable buffer of `cap` bytes.
    unsafe {
        ptr::copy_nonoverlapping(bytes.as_ptr(), dst.cast::<u8>(), count);
        *dst.add(count) = 0;
    }
}

unsafe fn input_string<'a>(value: *const c_char, label: &str) -> Result<&'a CStr, String> {
    if value.is_null() {
        return Err(format!("{label} is required"));
    }
    // SAFETY: inputs are required by the ABI to point to NUL-terminated strings.
    let string = unsafe { CStr::from_ptr(value) };
    if string.to_bytes().is_empty() {
        return Err(format!("{label} is required"));
    }
    Ok(string)
}

#[unsafe(no_mangle)]
pub extern "C" fn voxtype_asr_version() -> u32 {
    // This safe anchor also ensures Cargo links the C-API-enabled TinyASR crate.
    let rust_version = upstream::version();
    // SAFETY: this is a no-argument function from the pinned TinyASR header.
    let c_version = unsafe { tinyasr_version() };
    debug_assert_eq!(rust_version, c_version);
    c_version
}

/// Open a model and one language-specific streaming session.
///
/// Paths and language are borrowed only for this call. On success the returned
/// opaque pointer owns both TinyASR objects and must be released by close.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn voxtype_asr_open(
    model_path: *const c_char,
    vad_path: *const c_char,
    language: *const c_char,
    error: *mut c_char,
    error_cap: usize,
) -> *mut c_void {
    write_error(error, error_cap, "");
    let result = (|| {
        // SAFETY: validated non-null NUL-terminated strings are borrowed only
        // during the synchronous TinyASR load/session constructor calls.
        let model_path = unsafe { input_string(model_path, "ASR model path")? };
        let vad_path = unsafe { input_string(vad_path, "VAD model path")? };
        let language = unsafe { input_string(language, "language")? };
        let mut load_error = [0i8; ERROR_CAP];
        // SAFETY: arguments are valid strings and error buffer is writable.
        let models = unsafe {
            tinyasr_load_file(
                model_path.as_ptr(),
                vad_path.as_ptr(),
                load_error.as_mut_ptr(),
                load_error.len(),
            )
        };
        if models.is_null() {
            // SAFETY: TinyASR fills a NUL-terminated error buffer.
            let reason = unsafe { CStr::from_ptr(load_error.as_ptr()) }
                .to_string_lossy()
                .into_owned();
            return Err(if reason.is_empty() {
                "TinyASR could not load model files".to_owned()
            } else {
                reason
            });
        }

        let available = (0..unsafe { tinyasr_lang_count(models) }).any(|index| {
            // SAFETY: model is live and index is within the reported count.
            let code = unsafe { tinyasr_lang(models, index) };
            !code.is_null()
                && unsafe { CStr::from_ptr(code) }
                    .to_bytes()
                    .eq_ignore_ascii_case(language.to_bytes())
        });
        if !available {
            // SAFETY: models was successfully created and has not been freed.
            unsafe { tinyasr_free(models) };
            return Err(format!(
                "language '{}' is not present in the selected TinyASR model",
                language.to_string_lossy()
            ));
        }

        let mut session_error = [0i8; ERROR_CAP];
        // beam=1 selects TinyASR's documented greedy streaming mode.
        // low_cpu=0 leaves the library's normal execution path enabled.
        // SAFETY: model and language remain valid for this synchronous call.
        let session = unsafe {
            tinyasr_session_new(
                models,
                language.as_ptr(),
                None,
                1,
                0,
                session_error.as_mut_ptr(),
                session_error.len(),
            )
        };
        if session.is_null() {
            // SAFETY: TinyASR fills a NUL-terminated error buffer.
            let reason = unsafe { CStr::from_ptr(session_error.as_ptr()) }
                .to_string_lossy()
                .into_owned();
            // SAFETY: models was successfully created and has not been freed.
            unsafe { tinyasr_free(models) };
            return Err(if reason.is_empty() {
                "TinyASR could not create a recognition session".to_owned()
            } else {
                reason
            });
        }
        Ok(Box::into_raw(Box::new(Handle { models, session })).cast())
    })();

    match result {
        Ok(handle) => handle,
        Err(message) => {
            write_error(error, error_cap, &message);
            ptr::null_mut()
        }
    }
}

unsafe fn copy_response(response: *const c_char, out: *mut u8, out_cap: usize) -> isize {
    if response.is_null() || out.is_null() || out_cap == 0 {
        return INVALID_ARGUMENT;
    }
    // TinyASR documents returned JSON as object-owned and valid until its next
    // call. Copy it now; callers own the output buffer after this returns.
    // SAFETY: response is a TinyASR-owned NUL-terminated string.
    let bytes = unsafe { CStr::from_ptr(response) }.to_bytes();
    if bytes.len() > out_cap {
        return OUTPUT_TOO_SMALL;
    }
    // SAFETY: `out` points to at least out_cap writable bytes.
    unsafe { ptr::copy_nonoverlapping(bytes.as_ptr(), out, bytes.len()) };
    bytes.len() as isize
}

#[unsafe(no_mangle)]
pub unsafe extern "C" fn voxtype_asr_push(
    handle: *mut c_void,
    pcm: *const c_float,
    len: usize,
    out: *mut u8,
    out_cap: usize,
) -> isize {
    if handle.is_null() || pcm.is_null() || len == 0 || out.is_null() || out_cap == 0 {
        return INVALID_ARGUMENT;
    }
    // SAFETY: the C caller guarantees pcm points to len readable float values
    // for the duration of this call; TinyASR never retains this input memory.
    let samples = unsafe { std::slice::from_raw_parts(pcm, len) };
    if !valid_audio(samples) {
        return INVALID_ARGUMENT;
    }
    // SAFETY: a handle can only be created by voxtype_asr_open and must be
    // externally serialized; Go's engine mutex enforces this contract.
    let handle = unsafe { &mut *handle.cast::<Handle>() };
    // SAFETY: handle owns a live session and samples are valid for this call.
    let response = unsafe { tinyasr_session_push(handle.session, pcm, len) };
    // SAFETY: TinyASR owns response until its next call; copy immediately.
    unsafe { copy_response(response, out, out_cap) }
}

#[unsafe(no_mangle)]
pub unsafe extern "C" fn voxtype_asr_finish(
    handle: *mut c_void,
    out: *mut u8,
    out_cap: usize,
) -> isize {
    if handle.is_null() || out.is_null() || out_cap == 0 {
        return INVALID_ARGUMENT;
    }
    // SAFETY: handle was created by voxtype_asr_open and is serialized by Go.
    let handle = unsafe { &mut *handle.cast::<Handle>() };
    // SAFETY: handle owns a live TinyASR session.
    let response = unsafe { tinyasr_session_finish(handle.session) };
    // SAFETY: copy the object-owned response before any subsequent TinyASR call.
    unsafe { copy_response(response, out, out_cap) }
}

#[unsafe(no_mangle)]
pub unsafe extern "C" fn voxtype_asr_close(handle: *mut c_void) {
    if handle.is_null() {
        return;
    }
    // SAFETY: only pointers returned by open may be passed here; ownership is
    // consumed exactly once. Go serializes this with all inference calls.
    let handle = unsafe { Box::from_raw(handle.cast::<Handle>()) };
    unsafe {
        tinyasr_session_free(handle.session);
        tinyasr_free(handle.models);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{ffi::CString, ptr};

    #[test]
    fn reports_upstream_version() {
        assert!(voxtype_asr_version() > 0);
    }

    #[test]
    fn missing_model_is_reported_without_a_handle() {
        let model = CString::new("/tmp/voxtype-tinyasr-no-such-model.tzf").unwrap();
        let vad = CString::new("/tmp/voxtype-tinyasr-no-such-vad.onnx").unwrap();
        let language = CString::new("en").unwrap();
        let mut error = [0i8; ERROR_CAP];
        // SAFETY: all strings and the error buffer meet the C ABI contract.
        let handle = unsafe {
            voxtype_asr_open(
                model.as_ptr(),
                vad.as_ptr(),
                language.as_ptr(),
                error.as_mut_ptr(),
                error.len(),
            )
        };
        assert!(handle.is_null());
        assert!(
            !unsafe { CStr::from_ptr(error.as_ptr()) }
                .to_bytes()
                .is_empty()
        );
    }

    #[test]
    fn invalid_model_files_are_reported_without_a_handle() {
        let stem = format!("voxtype-invalid-tinyasr-{}", std::process::id());
        let model_path = std::env::temp_dir().join(format!("{stem}.tzf"));
        let vad_path = std::env::temp_dir().join(format!("{stem}.onnx"));
        std::fs::write(&model_path, b"not a TinyASR model").unwrap();
        std::fs::write(&vad_path, b"not an ONNX model").unwrap();
        let model = CString::new(model_path.to_string_lossy().as_bytes()).unwrap();
        let vad = CString::new(vad_path.to_string_lossy().as_bytes()).unwrap();
        let language = CString::new("en").unwrap();
        let mut error = [0i8; ERROR_CAP];
        // SAFETY: all strings and the error buffer meet the C ABI contract.
        let handle = unsafe {
            voxtype_asr_open(
                model.as_ptr(),
                vad.as_ptr(),
                language.as_ptr(),
                error.as_mut_ptr(),
                error.len(),
            )
        };
        let _ = std::fs::remove_file(model_path);
        let _ = std::fs::remove_file(vad_path);
        assert!(handle.is_null());
        assert!(
            !unsafe { CStr::from_ptr(error.as_ptr()) }
                .to_bytes()
                .is_empty()
        );
    }

    #[test]
    fn validates_invalid_audio_and_null_cleanup() {
        let mut out = [0u8; 64];
        let sample = [2.0f32];
        assert!(!valid_audio(&sample));
        assert!(!valid_audio(&[]));
        assert!(valid_audio(&[0.0, -1.0, 1.0]));
        // SAFETY: sample and output buffers are valid for these calls.
        assert_eq!(
            unsafe {
                voxtype_asr_push(
                    ptr::null_mut(),
                    sample.as_ptr(),
                    1,
                    out.as_mut_ptr(),
                    out.len(),
                )
            },
            INVALID_ARGUMENT
        );
        unsafe { voxtype_asr_close(ptr::null_mut()) };
    }

    #[test]
    fn response_copy_is_bounded_and_reports_required_capacity() {
        let response = CString::new("[{}]").unwrap();
        let mut too_small = [0u8; 2];
        let mut enough = [0u8; 4];
        // SAFETY: response is a valid C string and both output buffers are
        // writable for the supplied capacities.
        assert_eq!(
            unsafe { copy_response(response.as_ptr(), too_small.as_mut_ptr(), too_small.len()) },
            OUTPUT_TOO_SMALL
        );
        assert_eq!(
            unsafe { copy_response(response.as_ptr(), enough.as_mut_ptr(), enough.len()) },
            4
        );
        assert_eq!(&enough[..4], b"[{}]");
    }
}
