<p align="center">
  <img src="assets/branding/taypza-logo.svg" alt="Taypza — Speak. Type. Done." width="420">
</p>

# Taypza

**Speak. Type. Done.** · **Fast, private, offline speech-to-text.**

Taypza is an offline-first desktop speech-to-text app for Windows 10/11 and Linux (Android is planned). It captures mono 16 kHz float32 microphone audio, streams it to the official TinyASR engine, and shows replaceable live hypotheses separately from finalized text. On Windows, finalized speech is typed progressively as Unicode keyboard input in small character batches, avoiding a separate system call for every character. If an application blocks synthetic keyboard input, Taypza falls back to word-wise clipboard paste (restoring the previous clipboard) and then focused-control `WM_CHAR` messages. It preserves your own edits and refuses to redirect into an app if focus changes. On Linux, audio capture, recognition, and the preview/committed UI run with the same engine; global hotkeys and foreground text injection are Windows-only for now.

- **Private by default:** audio stays on the device in a bounded in-memory queue and is not written to disk.
- **Manual models:** TinyASR recognizer and VAD files are user-managed; Taypza never downloads them at startup.
- **Automatic language detection:** the default `Auto` mode uses TinyASR's bundled offline `tinylid` model to identify Persian or English from audio before recognition. Manual Persian and English modes remain available in the language selector.
- **Focused workflow:** Windows global shortcuts (`Ctrl+Shift+Space` to start, `Ctrl+Shift+F11` to stop by default) and manual-edit-preserving text insertion.

## Current UI and interaction update

The embedded interface is now a compact 320 × 130 px dictation widget based on the supplied reference: microphone/status, animated waveform, and Auto / فارسی / English selector only. The desktop window's initial size is reduced accordingly. `Ctrl+Shift+Space` now toggles dictation (start on the first press, stop/finalize on the next); the legacy dedicated stop shortcut remains available.

Auto language selection first evaluates a 2.4 s audio window, then checks every additional 0.6 s up to 4.5 s. A very strong result (0.95) can be accepted immediately; medium-confidence results (0.74+) are accepted from the later, longer window (at least 3.0 s); overlapping predictions are not counted as independent votes. For short utterances, a final result of at least 0.62 may be accepted; otherwise Taypza uses the last confident language or English as a clearly reported fallback. It calls TinyASR’s official `tinylid_detect` API, using the detector’s candidate-confidence result instead of manually renormalizing only Persian and English scores. These are conservative heuristics; real accuracy still depends on microphone quality, speech duration, and the supplied model. It does **not** make the current single-language TinyASR session bilingual: switching languages inside one utterance still requires a future multilingual / segmented-recognition design.

Windows progressive text insertion sends only finalized words, preserves each TinyASR word boundary, and keeps punctuation/no-space join tokens attached to the preceding word. A single ordered background worker prevents text-insertion timing from blocking ASR audio processing. The primary path sends Unicode keyboard input in four-rune batches with a short inter-batch cadence, without touching the clipboard. If a target application blocks synthetic keyboard input, Taypza falls back to a word-wise clipboard transaction that restores the previous clipboard, then to focused-control `WM_CHAR` messages. This approximates a smooth native typing effect; exact timing and behavior still vary by target application and cannot be guaranteed identical to Telegram's own internal implementation. Windows does not provide a universal text-insertion API that works in every application/control; elevated apps, protected fields, custom-rendered editors, and apps that reject synthetic input can still block insertion. The current target capture also depends on the foreground window at dictation start. The floating window now uses Wails’ own `Show()` path after runtime readiness so its WebView2 controller is shown too. It applies `WS_EX_NOACTIVATE` only during the show transition, removes it immediately afterward, and intercepts `WM_MOUSEACTIVATE` to keep clicks from activating the widget. This Windows-specific behavior still requires testing on a real Windows desktop; a source-level change cannot guarantee identical behavior across all WebView2/runtime versions.

## Development

The production build requires Go 1.27+, CGO, Rust/Cargo, the Wails v3.2.0 CLI, a C toolchain, and Linux desktop dependencies (GTK4 and WebKitGTK 6.0). Windows 10/11 x64 are the primary release targets; Windows builds use the MinGW/LLVM `lld` workflow documented in [native build and model setup](docs/native-build.md).

```sh
go test ./...
cargo test --manifest-path native/voxtype-asr/Cargo.toml
task build
```

`task build` (also available through `make build`) tests and builds the pinned static TinyASR adapter, strips LLVM bitcode metadata sections from the Rust archive, runs the native-tag Go suite, regenerates Wails bindings and Windows resources, and writes `bin/taypza.exe` on Windows or `bin/taypza` on Linux. The Windows executable uses the GUI subsystem so it does not open a console window. For manual build steps, model setup, environment variables, and Windows linker requirements, see [docs/native-build.md](docs/native-build.md).

## Windows distribution (Installer + Portable)

The Windows x64 release pipeline creates both distribution formats from the same production executable:

```sh
# From WSL2/Ubuntu with the Windows cross-build toolchain installed
make package-windows

# If bin/taypza.exe has already been built, package only:
./scripts/package-windows.sh --no-build
```

Artifacts are written to `bin/release/`:

- `Taypza-Setup-0.1.0-win-x64.exe` — per-user NSIS installer, Start Menu/Desktop shortcuts, WebView2 Evergreen bootstrapper, and an uninstaller.
- `Taypza-Portable-0.1.0-win-x64.zip` — self-contained app folder with a hidden-window VBS launcher and a local `data/` directory. The portable copy keeps its settings and models beside the executable.
- `SHA256SUMS.txt` — SHA-256 checksums for both release artifacts.

The installer preserves `%APPDATA%\Taypza` when uninstalled. The portable launcher sets `TAYPZA_DATA_DIR` to its local `data` folder, so its settings/models are isolated from an installed copy. **Speech model files are intentionally not bundled**: they have separate distribution terms and are user-managed. Follow `README-models.txt` in the installer or `README.txt` in the portable archive to install the official model files.

The packaging script expects the pinned Go/Rust/MinGW/LLVM/Wails toolchain documented in [native build and model setup](docs/native-build.md), plus NSIS and `curl`. It downloads Microsoft's official WebView2 Evergreen Bootstrapper for the installer. Code signing is not configured; unsigned public releases may show a Windows SmartScreen warning.

## Models, data, and migration

Taypza stores its per-user data under `<os.UserConfigDir>/Taypza` — `~/.config/Taypza` on Linux (or `$XDG_CONFIG_HOME/Taypza`) and `%AppData%\Taypza` on Windows. Recognizer, VAD, and language-detection files live in its `models/` subdirectory by default (`en-fa.tzf`, `silero_vad.onnx`, and `tinylid.bin`). `TAYPZA_DATA_DIR` overrides the data root (legacy `VOXTYPE_DATA_DIR` is accepted as a fallback).

On startup, Taypza performs a copy-only migration from legacy `VoiceType` and `voxtype` data directories (config, cache, and Linux XDG data locations). It copies `settings.json` and `models/**`, never modifies or deletes the old directories, never overwrites existing Taypza files, and safely skips files already migrated if a previous run was interrupted. Model file formats and manual environment overrides (`TAYPZA_TINYASR_MODEL`, `TAYPZA_TINYASR_VAD`, `TAYPZA_TINYASR_LANGUAGE`, `TAYPZA_TINYLID_MODEL` and their legacy `VOXTYPE_*` aliases) are preserved. See [model setup](docs/native-build.md) for the full environment-variable table and download instructions.

## Branding assets

The committed brand system lives in `assets/branding/` (SVG logo, standalone symbol, transparent PNGs, app icon, and multi-size Windows ICO), `packaging/windows/` (version metadata and manifest), `packaging/linux/` (desktop entry, AppStream metainfo, and hicolor icons), and `cmd/voxtype/` (embedded UI assets). Windows `.syso` resource objects are generated build artifacts and are intentionally not committed. Regenerate the deterministic assets and Windows resource object with:

```sh
task branding
```

Internal identifiers such as the Go module `voxtype`, `cmd/voxtype`, Wails binding paths, and the Rust crate `native/voxtype-asr` remain unchanged to preserve imports, bindings, and native ABI compatibility.

## Licensing

Taypza and the linked TinyASR source are GPL-3.0-or-later. TinyASR source, its license, and the pinned upstream revision are included under `native/tinyasr/`. Models have separate repository terms and are not included. See [third-party licensing](docs/licensing.md).
