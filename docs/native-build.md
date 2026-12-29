# Native TinyASR integration

VoiceType pins the official TinyASR source at commit `39021c5372df3d311c9968583c60331e03ab097b` in `native/tinyasr/`. Only its Rust source, C headers, README, and GPL license are included; model packs remain separate user-managed files.

## Linux build and tests

Requirements are Go with CGO enabled, Rust/Cargo, a C toolchain with GNU `objcopy`, and the Linux desktop dependencies required by Wails.

```sh
cargo test --manifest-path native/voxtype-asr/Cargo.toml
cargo build --release --manifest-path native/voxtype-asr/Cargo.toml
objcopy --remove-section=.llvmbc --remove-section=.llvmcmd native/voxtype-asr/target/release/libvoxtype_asr.a
go test ./...
go test -tags tinyasr ./...
wails3 build
```

`wails3 build` runs the Go tests first, tests and builds the static Rust adapter, strips LLVM bitcode metadata sections from Rust's static archive for Go's external linker, runs the native-tag Go suite, regenerates Wails bindings, and links the release app with the `tinyasr` Go build tag. The resulting TinyASR code is linked into `bin/voxtype`; the model files are not.

## Windows 11 x64 build

Windows uses the GNU/MinGW toolchain consistently: Go CGo invokes MinGW GCC,
and Rust targets `x86_64-pc-windows-gnu`. The MSVC Rust target is not mixed with
the GCC CGo linker. The implementation and cross-build were verified with Go
1.27.4, Rust 1.101.0, MinGW-w64 GCC 13.2 POSIX, MinGW binutils 2.41.90, and
LLVM lld 23.1.8. On a native Windows 11 machine, install the matching MSYS2
MinGW-w64 x64 POSIX GCC/binutils toolchain and add its `mingw64/bin` directory
to `PATH`. Also install Go 1.27.4, Rust 1.101.0, Wails v3.2.0, and the Rust GNU
target:

```powershell
rustup target add x86_64-pc-windows-gnu
go version
rustc -V
x86_64-w64-mingw32-gcc --version
x86_64-w64-mingw32-objcopy --version
```

The Windows executable must be linked with LLVM `lld`, not GNU ld 2.41. GNU ld
turns Rust's `IMAGE_REL_AMD64_SECREL` TLS-offset relocations into
`IMAGE_REL_BASED_HIGHLOW` base relocations in `.text`; under ASLR the Windows
loader then adds the image load delta to those TLS displacements and TinyASR
crashes on model loading with `0xc0000005`. `scripts/windows-mingw-cc` keeps
MinGW GCC for compilation and libraries, but switches the final linker through
`scripts/windows-lld.specs` to `ld.lld`. The wrapper finds `ld.lld` from
`PATH` or from the installed Rust toolchain's sysroot; installing MSYS2's
`mingw-w64-x86_64-lld` package puts `ld.lld.exe` on `PATH` for both Go and Rust
test links.

From an MSYS2 MinGW64 shell at the project root, use the wrapper for every
Windows Go link step (tests, production binary, and Wails builds), and pass the
same linker behavior to Cargo when it links Rust test executables:

```sh
export CC="sh $PWD/scripts/windows-mingw-cc"
export CXX=x86_64-w64-mingw32-g++
export RUSTFLAGS="-C link-arg=-fno-use-linker-plugin -C link-arg=-specs=$(cygpath -m "$PWD/scripts/windows-lld.specs")"
cargo test --target x86_64-pc-windows-gnu --manifest-path native/voxtype-asr/Cargo.toml
cargo build --release --target x86_64-pc-windows-gnu --manifest-path native/voxtype-asr/Cargo.toml
x86_64-w64-mingw32-objcopy --remove-section=.llvmbc --remove-section=.llvmcmd native/voxtype-asr/target/x86_64-pc-windows-gnu/release/libvoxtype_asr.a
go test ./...
go test -tags tinyasr ./...
wails3 build -tags tinyasr
```

`Taskfile.yml` selects those Rust, objcopy, and `.exe` build commands on
Windows and uses `scripts/windows-mingw-cc` for its Windows Go test and build
links. The Windows Go adapter links the target archive plus the native
libraries reported by `rustc --print native-static-libs` for this target:
`kernel32`, `ntdll`, `userenv`, `ws2_32`, `dbghelp`, and `synchronization`.
Windows cgo and WASAPI capture require CGO enabled and MinGW GCC discoverable
as `gcc` in `PATH`. The Wails build writes `bin/voxtype.exe`.

`TestWindowsExecutableHasNoTextBaseRelocations` in `internal/asr` verifies that
the linked Windows test binary has no HIGHLOW base relocations in executable
sections. `TestNativeEngineLoadModel` loads the real model and VAD through the
native adapter without starting the frontend or microphone when
`VOXTYPE_TINYASR_MODEL` and `VOXTYPE_TINYASR_VAD` are set.

Install the official uncompressed `en-fa.tzf` and `silero_vad.onnx` outside
the binary. On Windows, `os.UserConfigDir()` selects the user's roaming
application data directory; the same model path and language environment
overrides documented above remain available.

WSL2 cross-compilation uses `GOOS=windows GOARCH=amd64 CGO_ENABLED=1` and
`CC="sh $PWD/scripts/windows-mingw-cc"` (with `CXX=x86_64-w64-mingw32-g++`).
Cross-compiled Rust tests use
`CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$PWD/scripts/windows-mingw-cc"`.
Cross-compilation alone does not validate WASAPI, hotkey registration,
`SendInput`, Windows focus, UIPI, or model-file access under Windows. Where WSL
interop is available, the resulting Windows test executables can be run
natively on the Windows host for model-load and inference checks.

## Install model files manually

TinyASR requires one uncompressed `.tzf` recognizer pack and one uncompressed `silero_vad.onnx` file. The default configuration uses English/Persian pack `en-fa.tzf`, language `en`, and paths under `$(go env GOPATH)` is not used. VoiceType defaults to:

```text
~/.config/voxtype/models/en-fa.tzf
~/.config/voxtype/models/silero_vad.onnx
```

Download the official compressed files from [TelegramMessenger/TinyASR](https://huggingface.co/TelegramMessenger/TinyASR/tree/main/models), then decompress them. VoiceType does not download models on startup:

```sh
mkdir -p "$HOME/.config/voxtype/models" /tmp/voxtype-tinyasr
hf download TelegramMessenger/TinyASR models/en-fa.tzf.gz --local-dir /tmp/voxtype-tinyasr
hf download TelegramMessenger/TinyASR models/silero_vad.onnx.gz --local-dir /tmp/voxtype-tinyasr
gzip -dc /tmp/voxtype-tinyasr/models/en-fa.tzf.gz > "$HOME/.config/voxtype/models/en-fa.tzf"
gzip -dc /tmp/voxtype-tinyasr/models/silero_vad.onnx.gz > "$HOME/.config/voxtype/models/silero_vad.onnx"
```

`hf` is the Hugging Face CLI. The user can instead put compatible files anywhere and configure all three values:

```sh
VOXTYPE_TINYASR_MODEL=/path/to/model.tzf \
VOXTYPE_TINYASR_VAD=/path/to/silero_vad.onnx \
VOXTYPE_TINYASR_LANGUAGE=en ./bin/voxtype
```

`VOXTYPE_TINYASR_LANGUAGE` must name exactly one language present in the selected pack. The `en-fa` pack includes `en` and `fa`; the app language selector changes the language for the next session. TinyASR validates model format and available language when a recording is started and reports load errors in the app.

## Boundary and ownership

The Rust static library wraps the pinned official `include/tinyasr.h` API. It owns model/session handles, calls `tinyasr_session_push` and `tinyasr_session_finish`, and copies each object-owned JSON result to a Go-provided output buffer before another TinyASR call. Go owns configuration, the bounded streaming queue, JSON event translation, and session text state. It copies each callback-owned audio chunk (at most 320 mono float samples) into a 64-chunk queue; a worker makes one CGO call per chunk, and no Go memory is retained by Rust.

TinyASR `partial` events update replaceable preview only. `commit` events append to final text with unique session IDs. `replace` events are surfaced as errors and never rewrite already committed text. This integration does not inject text into other applications.
