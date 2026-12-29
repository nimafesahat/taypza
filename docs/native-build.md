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

## Windows 11 x64 build

Windows uses the GNU/MinGW toolchain consistently: Go CGo invokes MinGW GCC, and Rust targets `x86_64-pc-windows-gnu`. The MSVC Rust target is not mixed with the GCC CGo linker. The implementation and cross-build were verified with Go 1.27.4, Rust 1.101.0, MinGW-w64 GCC 13.2 POSIX, MinGW binutils 2.41.90, and LLVM lld 23.1.8. On a native Windows 11 machine, install the matching MSYS2 MinGW-w64 x64 POSIX GCC/binutils toolchain and add its `mingw64/bin` directory to `PATH`. Also install Go 1.27.4, Rust 1.101.0, Wails v3.2.0, and the Rust GNU target:

```powershell
rustup target add x86_64-pc-windows-gnu
go version
rustc -V
x86_64-w64-mingw32-gcc --version
x86_64-w64-mingw32-objcopy --version
```

The Windows executable must be linked with LLVM `lld`, not GNU ld 2.41. GNU ld turns Rust's `IMAGE_REL_AMD64_SECREL` TLS-offset relocations into `IMAGE_REL_BASED_HIGHLOW` base relocations in `.text`; under ASLR the Windows loader then adds the image load delta to those TLS displacements and TinyASR crashes on model loading with `0xc0000005`. `scripts/windows-mingw-cc` keeps MinGW GCC for compilation and libraries, but switches the final linker through `scripts/windows-lld.specs` to `ld.lld`. The wrapper finds `ld.lld` from `PATH` or from the installed Rust toolchain's sysroot; installing MSYS2's `mingw-w64-x86_64-lld` package puts `ld.lld.exe` on `PATH` for both Go and Rust test links.

From an MSYS2 MinGW64 shell at the project root, use the wrapper for every Windows Go link step (tests, production binary, and Wails builds), and pass the same linker behavior to Cargo when it links Rust test executables:

```sh
export CC="sh $PWD/scripts/windows-mingw-cc"
export CXX=x86_64-w64-mingw32-g++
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

Taypza's Windows executable metadata is generated from committed sources with the Wails v3 CLI:

```sh
wails3 generate syso -arch amd64 \
  -icon assets/branding/taypza.ico \
  -manifest packaging/windows/taypza.exe.manifest \
  -info packaging/windows/info.json \
  -out cmd/voxtype/taypza_windows_amd64.syso
```

`task syso` runs this command, and `task build` runs it before the final Go link. The committed `cmd/voxtype/taypza_windows_amd64.syso` is automatically included by Go for Windows amd64 builds. It contains the multi-size icon (16, 24, 32, 48, 64, 128, and 256 px) as resource ID `3` (matching Wails' `NewIconFromResource(..., 3)` window icon lookup), the application manifest, and the VersionInfo strings (`ProductName=Taypza`, `FileDescription=Taypza — Speak. Type. Done.`, `OriginalFilename=taypza.exe`, version `0.1.0.0`). `TestWindowsResourceFileContainsIconAndTaypzaMetadata` checks those resources.

WSL2 cross-compilation uses `GOOS=windows GOARCH=amd64 CGO_ENABLED=1` and `CC="sh $PWD/scripts/windows-mingw-cc"` (with `CXX=x86_64-w64-mingw32-g++`). Cross-compiled Rust tests use `CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$PWD/scripts/windows-mingw-cc"`. Cross-compilation alone does not validate WASAPI, hotkey registration, `SendInput`, Windows focus, UIPI, or model-file access under Windows. Where WSL interop is available, the resulting Windows test executables can be run natively on the Windows host for model-load and inference checks.

## Environment variables and legacy aliases

Taypza reads the new `TAYPZA_*` names first. If a `TAYPZA_*` variable is unset or empty, its pre-rebrand `VOXTYPE_*` equivalent is used as a compatibility fallback:

| Purpose | Primary | Legacy fallback |
| --- | --- | --- |
| Per-user data root | `TAYPZA_DATA_DIR` | `VOXTYPE_DATA_DIR` |
| TinyASR recognizer path | `TAYPZA_TINYASR_MODEL` | `VOXTYPE_TINYASR_MODEL` |
| TinyASR VAD path | `TAYPZA_TINYASR_VAD` | `VOXTYPE_TINYASR_VAD` |
| TinyASR language | `TAYPZA_TINYASR_LANGUAGE` | `VOXTYPE_TINYASR_LANGUAGE` |
| Global start shortcut | `TAYPZA_START_HOTKEY` | `VOXTYPE_START_HOTKEY` |
| Global stop shortcut | `TAYPZA_STOP_HOTKEY` | `VOXTYPE_STOP_HOTKEY` |
| Opt-in real-model test | `TAYPZA_TINYASR_REAL_TEST` | `VOXTYPE_TINYASR_REAL_TEST` |
| Test audio directory | `TAYPZA_TINYASR_TEST_AUDIO_DIR` | `VOXTYPE_TINYASR_TEST_AUDIO_DIR` |
| Opt-in audio hardware test | `TAYPZA_AUDIO_HARDWARE_TEST` | `VOXTYPE_AUDIO_HARDWARE_TEST` |

A non-empty primary value always wins, including `0` overriding a legacy flag of `1`. Values are whitespace-trimmed. The compatibility resolution lives in `internal/envconfig`.

## Install model files manually

TinyASR requires one uncompressed `.tzf` recognizer pack and one uncompressed `silero_vad.onnx` file. The default configuration uses the English/Persian pack `en-fa.tzf`, language `en`, and the Taypza per-user data directory. Taypza does not use `$(go env GOPATH)`. The defaults are:

```text
Linux:   ~/.config/Taypza/models/en-fa.tzf
         ~/.config/Taypza/models/silero_vad.onnx
Windows: %AppData%\Taypza\models\en-fa.tzf
         %AppData%\Taypza\models\silero_vad.onnx
```

On Linux, `$XDG_CONFIG_HOME/Taypza/models/` takes precedence over `~/.config/Taypza/models/` when `XDG_CONFIG_HOME` is set. `TAYPZA_DATA_DIR` (or legacy `VOXTYPE_DATA_DIR`) moves both the settings and default model directory.

Download the official compressed files from [TelegramMessenger/TinyASR](https://huggingface.co/TelegramMessenger/TinyASR/tree/main/models), then decompress them. Taypza does not download models on startup:

```sh
MODEL_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/Taypza/models"
mkdir -p "$MODEL_DIR" /tmp/taypza-tinyasr
hf download TelegramMessenger/TinyASR models/en-fa.tzf.gz --local-dir /tmp/taypza-tinyasr
hf download TelegramMessenger/TinyASR models/silero_vad.onnx.gz --local-dir /tmp/taypza-tinyasr
gzip -dc /tmp/taypza-tinyasr/models/en-fa.tzf.gz > "$MODEL_DIR/en-fa.tzf"
gzip -dc /tmp/taypza-tinyasr/models/silero_vad.onnx.gz > "$MODEL_DIR/silero_vad.onnx"
```

`hf` is the Hugging Face CLI. The user can instead put compatible files anywhere and configure all three values:

```sh
TAYPZA_TINYASR_MODEL=/path/to/model.tzf \
TAYPZA_TINYASR_VAD=/path/to/silero_vad.onnx \
TAYPZA_TINYASR_LANGUAGE=en ./bin/taypza
```

`TAYPZA_TINYASR_LANGUAGE` must name exactly one language present in the selected pack. The `en-fa` pack includes `en` and `fa`; the app language selector changes the language for the next session. TinyASR validates model format and available language when a recording is started and reports load errors in the app.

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

The Rust static library wraps the pinned official `include/tinyasr.h` API. It owns model/session handles, calls `tinyasr_session_push` and `tinyasr_session_finish`, and copies each object-owned JSON result to a Go-provided output buffer before another TinyASR call. Go owns configuration, the bounded streaming queue, JSON event translation, and session text state. It copies each callback-owned audio chunk (at most 320 mono float samples) into a 64-chunk queue; a worker makes one CGO call per chunk, and no Go memory is retained by Rust.

TinyASR `partial` events update replaceable preview only. `commit` events append to final text with unique session IDs. `replace` events are surfaced as errors and never rewrite already committed text. Recognition is separate from text injection: on Windows, `internal/injection` inserts only committed text into the captured foreground window and aborts on focus changes; global hotkeys are also Windows-only. Neither behavior belongs to the TinyASR integration layer.
