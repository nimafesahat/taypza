# Native TinyASR integration

Taypza pins the official TinyASR source at commit `39021c5372df3d311c9968583c60331e03ab097b` in `native/tinyasr/`. Only its Rust source, C headers, README, and GPL license are included; model packs remain separate user-managed files.

## Linux build and tests

Requirements are Go with CGO enabled, Rust/Cargo, a C toolchain with GNU `objcopy`, and the Linux desktop dependencies required by Wails (GTK4 and WebKitGTK 6.0).

```sh
cargo test --manifest-path native/voxtype-asr/Cargo.toml
cargo build --release --manifest-path native/voxtype-asr/Cargo.toml
objcopy --remove-section=.llvmbc --remove-section=.llvmcmd native/voxtype-asr/target/release/libvoxtype_asr.a
go test ./...
go test -tags tinyasr ./...
task build
```

The repository `Taskfile.yml` (`task build`) runs the Go tests, tests and builds the static Rust adapter, strips LLVM bitcode metadata sections from Rust's static archive for Go's external linker, runs the native-tag Go suite, regenerates Wails bindings and the Windows resource object, and links the release app with the `tinyasr` Go build tag. The resulting TinyASR code is linked into `bin/taypza`; the model files are not. `task fmt` runs `gofmt` over `cmd`, `internal`, and `tools`.

### Linux desktop entry and icons

Packaging metadata lives under `packaging/linux/`:

- `com.taypza.Taypza.desktop` — desktop entry (`Name=Taypza`, `Icon=com.taypza.Taypza`, `Exec=taypza`, `StartupWMClass=com.taypza.Taypza`).
- `com.taypza.Taypza.metainfo.xml` — AppStream metadata for the same application ID.
- `hicolor/<size>x<size>/apps/com.taypza.Taypza.png` — icons from 16×16 through 512×512.

The desktop ID matches the Wails `Linux.ApplicationID` and `Linux.ProgramName` values (`com.taypza.Taypza` in `cmd/voxtype/main.go`). There is no installer or distro package format in this repository yet; the files are ready for a manual install or future packaging:

```sh
install -Dm755 bin/taypza ~/.local/bin/taypza
install -Dm644 packaging/linux/com.taypza.Taypza.desktop ~/.local/share/applications/com.taypza.Taypza.desktop
install -Dm644 packaging/linux/com.taypza.Taypza.metainfo.xml ~/.local/share/metainfo/com.taypza.Taypza.metainfo.xml
for size in 16x16 24x24 32x32 48x48 64x64 128x128 256x256 512x512; do
  install -Dm644 "packaging/linux/hicolor/$size/apps/com.taypza.Taypza.png" \
    "$HOME/.local/share/icons/hicolor/$size/apps/com.taypza.Taypza.png"
done
```

## Windows 10/11 x64 build

Windows uses the GNU/MinGW toolchain consistently: Go CGo invokes MinGW GCC, and Rust targets `x86_64-pc-windows-gnu`. The MSVC Rust target is not mixed with the GCC CGo linker. The implementation and cross-build were verified with Go 1.27.4, Rust 1.101.0, MinGW-w64 GCC 13.2 POSIX, MinGW binutils 2.41.90, and LLVM lld 23.1.8. On a native Windows 11 machine, install the matching MSYS2 MinGW-w64 x64 POSIX GCC/binutils toolchain and add its `mingw64/bin` directory to `PATH`. Also install Go 1.27.4, Rust 1.101.0, Wails v3.2.0, and the Rust GNU target:

```powershell
rustup target add x86_64-pc-windows-gnu
go version
rustc -V
x86_64-w64-mingw32-gcc --version
x86_64-w64-mingw32-objcopy --version
```

The Windows executable must be linked with LLVM `lld`, not GNU ld 2.41. GNU ld turns Rust's `IMAGE_REL_AMD64_SECREL` TLS-offset relocations into `IMAGE_REL_BASED_HIGHLOW` base relocations in `.text`; under ASLR the Windows loader then adds the image load delta to those TLS displacements and TinyASR crashes on model loading with `0xc0000005`. `scripts/windows-mingw-cc` keeps MinGW GCC for compilation and libraries, but switches the final linker through `scripts/windows-lld.specs` to `ld.lld`. The wrapper finds `ld.lld` from `PATH` or from the installed Rust toolchain's sysroot; installing MSYS2's `mingw-w64-x86_64-lld` package puts `ld.lld.exe` on `PATH` for both Go and Rust test links.

The confirmed Ubuntu 24.04 cross-packaging prerequisites for a clean machine are:

```sh
sudo apt update
sudo apt install gcc-mingw-w64-x86-64-posix binutils-mingw-w64-x86-64 lld nsis zip curl
```

From an MSYS2 MinGW64 shell at the project root, use the wrapper for every Windows Go link step (tests, production binary, and Wails builds), and pass the same linker behavior to Cargo when it links Rust test executables:

```sh
export CC="sh $PWD/scripts/windows-mingw-cc"
export RUSTFLAGS="-C link-arg=-fno-use-linker-plugin -C link-arg=-specs=$(cygpath -m "$PWD/scripts/windows-lld.specs")"
cargo test --target x86_64-pc-windows-gnu --manifest-path native/voxtype-asr/Cargo.toml
cargo build --release --target x86_64-pc-windows-gnu --manifest-path native/voxtype-asr/Cargo.toml
x86_64-w64-mingw32-objcopy --remove-section=.llvmbc --remove-section=.llvmcmd native/voxtype-asr/target/x86_64-pc-windows-gnu/release/libvoxtype_asr.a
go test ./...
go test -tags tinyasr ./...
task build
```

`Taskfile.yml` selects those Rust, objcopy, and `.exe` build commands on Windows and uses `scripts/windows-mingw-cc` for its Windows Go test and build links. The Windows Go adapter links the target archive plus the native libraries reported by `rustc --print native-static-libs` for this target: `kernel32`, `ntdll`, `userenv`, `ws2_32`, `dbghelp`, and `synchronization`. Windows cgo and WASAPI capture require CGO enabled and MinGW GCC discoverable as `gcc` in `PATH`. The Windows production output is `bin/taypza.exe`.

`TestWindowsExecutableHasNoTextBaseRelocations` in `internal/asr` verifies that the linked Windows test binary has no HIGHLOW base relocations in executable sections. `TestNativeEngineLoadModel` loads the real model and VAD through the native adapter without starting the frontend or microphone when `TAYPZA_TINYASR_MODEL` and `TAYPZA_TINYASR_VAD` are set.

### Windows resources, icon, and file properties

Taypza's Windows executable metadata is generated from the committed icon, manifest, and metadata inputs with the Wails v3 CLI. The root `VERSION` file supplies the Windows four-part version (for example `VERSION` `0.1.0` becomes `0.1.0.0`); `TAYPZA_VERSION` can override it for a release build:

```sh
./scripts/windows-syso.sh
```

`task syso` runs `scripts/windows-syso.sh`, and `task build` runs it before the final Go link. The script writes version-stamped temporary copies of `packaging/windows/info.json` and `packaging/windows/taypza.exe.manifest` and invokes `wails3 generate syso`. The generated `cmd/voxtype/taypza_windows_amd64.syso` is automatically included by Go for Windows amd64 builds. It is intentionally excluded from version control and source archives: the checked-in icon, manifest, and version metadata are the authoritative inputs, while the `.syso` is reproducibly generated during the build. Run `task syso` before invoking `go build` directly for Windows; `task build` handles this automatically. It contains the multi-size icon (16, 24, 32, 48, 64, 128, and 256 px) as resource ID `3` (matching Wails' `NewIconFromResource(..., 3)` window icon lookup), the application manifest, and the VersionInfo strings (`ProductName=Taypza`, `FileDescription=Taypza — Speak. Type. Done.`, `OriginalFilename=taypza.exe`, version `0.1.0.0` for the current `VERSION`). `TestWindowsResourceFileContainsIconAndTaypzaMetadata` checks those resources.

WSL2 cross-compilation uses `GOOS=windows GOARCH=amd64 CGO_ENABLED=1` and `CC="sh $PWD/scripts/windows-mingw-cc"`. Cross-compiled Rust tests use `CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$PWD/scripts/windows-mingw-cc"`. Cross-compilation alone does not validate WASAPI, hotkey registration, `SendInput`, Windows focus, UIPI, or model-file access under Windows. Where WSL interop is available, the resulting Windows test executables can be run natively on the Windows host for model-load and inference checks.

## Windows release packaging

After installing the documented Go 1.27+, Rust, Wails v3.2.0, MinGW-w64/LLVM toolchain, and Task runner, install the remaining Ubuntu/WSL packaging prerequisites:

```sh
sudo apt update
sudo apt install gcc-mingw-w64-x86-64-posix binutils-mingw-w64-x86-64 lld nsis zip curl
```

From the repository root, run:

```sh
make package-windows
```

The script resolves the project root from its own location, sets the Windows x64 cross-build environment, runs the authoritative `task build`, downloads Microsoft's official WebView2 Evergreen Bootstrapper when it is not already cached, and creates both the per-user NSIS installer and the portable ZIP under `dist/windows/` with `SHA256SUMS.txt`. The artifact version comes from the root `VERSION` file (or `TAYPZA_VERSION` if explicitly set). If `bin/taypza.exe` already exists and you only want to package it, run `./scripts/package-windows.sh --no-build`; no current working directory is assumed.

The installer installs under `%LOCALAPPDATA%\Programs\Taypza`, creates Start Menu and Desktop shortcuts, installs/updates WebView2, displays the project `LICENSE`, and registers an uninstaller. Uninstall deliberately preserves `%APPDATA%\Taypza` so user settings and models are not lost. The portable launcher sets `TAYPZA_DATA_DIR` to its own `data/` directory, keeping portable data isolated from the installed app.

The recognizer, VAD, and language-detector model files are not included in either distribution. They have separate upstream distribution terms; users install them into the model directory described in `README-models.txt` (installer) or `README.txt` (portable). Public releases are unsigned unless a trusted code-signing certificate is configured, so Windows SmartScreen may show an unknown-publisher warning.

## Environment variables and legacy aliases

Taypza reads the new `TAYPZA_*` names first. If a `TAYPZA_*` variable is unset or empty, its pre-rebrand `VOXTYPE_*` equivalent is used as a compatibility fallback:

| Purpose | Primary | Legacy fallback |
| --- | --- | --- |
| Per-user data root | `TAYPZA_DATA_DIR` | `VOXTYPE_DATA_DIR` |
| TinyASR recognizer path | `TAYPZA_TINYASR_MODEL` | `VOXTYPE_TINYASR_MODEL` |
| TinyASR VAD path | `TAYPZA_TINYASR_VAD` | `VOXTYPE_TINYASR_VAD` |
| TinyASR language | `TAYPZA_TINYASR_LANGUAGE` | `VOXTYPE_TINYASR_LANGUAGE` |
| TinyASR language detector model | `TAYPZA_TINYLID_MODEL` | `VOXTYPE_TINYLID_MODEL` |
| Global start shortcut | `TAYPZA_START_HOTKEY` | `VOXTYPE_START_HOTKEY` |
| Global stop shortcut | `TAYPZA_STOP_HOTKEY` | `VOXTYPE_STOP_HOTKEY` |
| Opt-in real-model test | `TAYPZA_TINYASR_REAL_TEST` | `VOXTYPE_TINYASR_REAL_TEST` |
| Test audio directory | `TAYPZA_TINYASR_TEST_AUDIO_DIR` | `VOXTYPE_TINYASR_TEST_AUDIO_DIR` |
| Opt-in audio hardware test | `TAYPZA_AUDIO_HARDWARE_TEST` | `VOXTYPE_AUDIO_HARDWARE_TEST` |

A non-empty primary value always wins, including `0` overriding a legacy flag of `1`. Values are whitespace-trimmed. The compatibility resolution lives in `internal/envconfig`.

## Install model files manually

TinyASR requires one uncompressed `.tzf` recognizer pack, one uncompressed `silero_vad.onnx` file, and one uncompressed `tinylid.bin` language-detection model (about 4.4 MB) for Auto mode. The default configuration uses the English/Persian pack `en-fa.tzf`, language mode `auto`, and the Taypza per-user data directory. Taypza does not use `$(go env GOPATH)`. The defaults are:

```text
Linux:   ~/.config/Taypza/models/en-fa.tzf
         ~/.config/Taypza/models/silero_vad.onnx
         ~/.config/Taypza/models/tinylid.bin
Windows: %AppData%\Taypza\models\en-fa.tzf
         %AppData%\Taypza\models\silero_vad.onnx
         %AppData%\Taypza\models\tinylid.bin
```

On Linux, `$XDG_CONFIG_HOME/Taypza/models/` takes precedence over `~/.config/Taypza/models/` when `XDG_CONFIG_HOME` is set. `TAYPZA_DATA_DIR` (or legacy `VOXTYPE_DATA_DIR`) moves both the settings and default model directory.

Download the official compressed files from [TelegramMessenger/TinyASR](https://huggingface.co/TelegramMessenger/TinyASR/tree/main/models), then decompress them. Taypza does not download models on startup:

```sh
MODEL_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/Taypza/models"
mkdir -p "$MODEL_DIR" /tmp/taypza-tinyasr
hf download TelegramMessenger/TinyASR models/en-fa.tzf.gz --local-dir /tmp/taypza-tinyasr
hf download TelegramMessenger/TinyASR models/silero_vad.onnx.gz --local-dir /tmp/taypza-tinyasr
hf download TelegramMessenger/TinyASR models/tinylid.bin.gz --local-dir /tmp/taypza-tinyasr
gzip -dc /tmp/taypza-tinyasr/models/en-fa.tzf.gz > "$MODEL_DIR/en-fa.tzf"
gzip -dc /tmp/taypza-tinyasr/models/silero_vad.onnx.gz > "$MODEL_DIR/silero_vad.onnx"
gzip -dc /tmp/taypza-tinyasr/models/tinylid.bin.gz > "$MODEL_DIR/tinylid.bin"
```

`hf` is the Hugging Face CLI. The user can instead put compatible files anywhere and configure the recognizer, VAD, and (for Auto mode) detector paths:

```sh
TAYPZA_TINYASR_MODEL=/path/to/model.tzf \
TAYPZA_TINYASR_VAD=/path/to/silero_vad.onnx \
TAYPZA_TINYLID_MODEL=/path/to/tinylid.bin \
TAYPZA_TINYASR_LANGUAGE=auto ./bin/taypza
```

`TAYPZA_TINYASR_LANGUAGE` accepts `auto` (the default), `en`, or `fa`. The `en-fa` pack includes `en` and `fa`. In Auto mode, Taypza buffers the start of the recording and calls TinyASR's official `tinylid_detect` function over the captured audio, with `silero_vad.onnx` configured on the detector. The detector selects between `fa` and `en` and returns a confidence that retains the model's probability mass for `other`; Taypza then loads the recognizer with that single language and replays all buffered audio in order. If `tinylid.bin` is missing or detection is unavailable, the UI reports that Auto detection is unavailable and recognition uses the previous confident language or English; manual `en`/`fa` modes do not need the detector file.

TinyASR API version 10 recognizes exactly one language per session and never guesses the language. The language is fixed for the whole dictation session; changing language requires a new session. Taypza therefore does not switch languages mid-session, and mixed Persian-English sentences use the selected session language (the `en-fa` model preserves common English technical terms in Persian speech, but sentence-level language switching inside one session is not supported by TinyASR). TinyASR validates model format and available language when a recording is started and reports load errors in the app.

## Per-user data and legacy migration

Taypza resolves its data root to `<os.UserConfigDir>/Taypza` unless `TAYPZA_DATA_DIR` or `VOXTYPE_DATA_DIR` overrides it. At startup, `internal/appdata.Prepare` creates the root and copies legacy data from these locations, in order:

1. `<UserConfigDir>/VoiceType` and `<UserConfigDir>/voxtype` (Windows `%AppData%`; Linux `$XDG_CONFIG_HOME` or `~/.config`)
2. `<UserCacheDir>/VoiceType` and `<UserCacheDir>/voxtype` (Windows `%LocalAppData%`; Linux `$XDG_CACHE_HOME` or `~/.cache`)
3. On Linux, `<XDG_DATA_HOME or ~/.local/share>/VoiceType` and `.../voxtype`

Only `settings.json` and regular files under `models/**` are copied. Migration is copy-only and no-clobber:

- Legacy directories are never modified or deleted.
- Existing Taypza files are never overwritten; previously migrated files are skipped on later runs.
- Each file is written to a temporary `.taypza-migrate-*` file in the destination directory, synced, then published without clobbering via a hard link (with a guarded rename fallback on filesystems without hard links).
- Symlinks and non-regular files are skipped. Interrupted temporary files are ignored; a later run completes any missing destination files.
- Migration errors are logged at startup without deleting anything or blocking the rest of the copy pass.

This preserves existing settings and previously downloaded ASR/VAD files, including models in the historical Windows location `%LocalAppData%\VoiceType\models`. On Windows, WebView2 user data now lives under `<data root>/webview2`; the old `%AppData%\voxtype.exe` directory is left untouched. `internal/settings.DefaultPath` points at `<data root>/settings.json`.

## Boundary and ownership

The Rust static library wraps the pinned official `include/tinyasr.h` API. It owns model/session handles, calls `tinyasr_session_push` and `tinyasr_session_finish`, and copies each object-owned JSON result to a Go-provided output buffer before another TinyASR call. Go owns configuration, the bounded streaming queue, JSON event translation, and session text state. It copies each callback-owned audio chunk (at most 320 mono float samples) into a 64-chunk queue; a worker makes one CGO call per chunk, and no Go memory is retained by Rust. The same static archive also exports the pinned `include/tinylid.h` C API; the Go native adapter calls `tinylid_load`, `tinylid_set_vad`, and the official `tinylid_detect` entry point. `tinylid_detect` performs the VAD/prediction/restriction path itself and returns the candidate probability with the model’s `other` class preserved. The tinylid model is loaded lazily once per process (about 4.4 MB on disk, about 31 MB dequantized in memory), reused across Auto sessions, and freed on shutdown.

Language selection lives in platform-independent `internal/langselect`: it validates `auto`/`en`/`fa`, first evaluates a 2.4 s window, checks every additional 0.6 s, and stops waiting after 4.5 s. Confidence of 0.95 permits an immediate decision; a result of at least 0.74 is accepted from the later, longer window (at least 3.0 s). Predictions over overlapping cumulative buffers are not treated as independent votes. At finalization, a result of at least 0.62 may be accepted for short utterances. Lower-confidence results use the configured fallback. The decision is made once per session so later noisy chunks cannot switch languages mid-utterance. `internal/asr.Stream` emits a `language` event, loads the recognizer with the chosen code, and replays buffered audio in order before processing live chunks.

TinyASR `partial` events update replaceable preview only. `commit` events append to final text with unique session IDs. `replace` events are surfaced as errors and never rewrite already committed text. Recognition is separate from text injection: on Windows, `internal/injection` inserts only committed text into the captured foreground window and aborts on focus changes. The primary progressive path uses Unicode `SendInput` in small batches. If synthetic keyboard input is unavailable before any text is accepted, Taypza falls back to a clipboard transaction that restores preservable clipboard contents, then to focused-control `WM_CHAR` messages. A partially accepted `SendInput` operation is never retried through another method, avoiding duplicate text. Global hotkeys are also Windows-only. Neither behavior belongs to the TinyASR integration layer.
