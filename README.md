<p align="center">
  <img src="assets/branding/taypza-logo.svg" alt="Taypza — Speak. Type. Done." width="420">
</p>

# Taypza

**Speak. Type. Done.** · **Fast, private, offline speech-to-text.**

Taypza is an offline-first desktop speech-to-text application for Windows 10/11 and Linux, with Android support planned. It captures mono 16 kHz float32 microphone audio, streams it to the official TinyASR engine, and displays replaceable live hypotheses separately from finalized text.

On Windows, finalized speech is progressively inserted as Unicode keyboard input in small character batches. If an application blocks synthetic keyboard input, Taypza can fall back to word-wise clipboard insertion (restoring the previous clipboard) and then focused-control `WM_CHAR` messages. It preserves user edits and avoids redirecting text if the foreground application changes.

- **Private by default:** Audio stays on the device in a bounded in-memory queue and is not written to disk.
- **Manual models:** TinyASR recognizer and VAD files are user-managed; Taypza does not download them at startup.
- **Automatic language detection:** Auto mode uses TinyASR's offline `tinylid` model to identify Persian or English before recognition.
- **Focused workflow:** Windows global shortcuts and progressive text insertion.

<p align="center">
  <a href="https://github.com/nimafesahat/taypza/releases/latest">
    <img src="https://img.shields.io/badge/Latest%20Release-GitHub-blue?style=for-the-badge&logo=github" alt="Latest GitHub Release">
  </a>
  <a href="https://github.com/nimafesahat/taypza/releases/latest/download/Taypza-Setup-0.1.0-win-x64.exe">
    <img src="https://img.shields.io/badge/Download-Windows%20Installer-2563EB?style=for-the-badge&logo=windows&logoColor=white" alt="Download Windows Installer">
  </a>
  <a href="https://github.com/nimafesahat/taypza/releases/latest/download/Taypza-Portable-0.1.0-win-x64.zip">
    <img src="https://img.shields.io/badge/Download-Portable%20ZIP-16A34A?style=for-the-badge&logo=windows&logoColor=white" alt="Download Portable ZIP">
  </a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux-blue" alt="Platform">
  <img src="https://img.shields.io/badge/Architecture-x64-informational" alt="Architecture">
  <img src="https://img.shields.io/badge/Speech-TinyASR-green" alt="TinyASR">
  <img src="https://img.shields.io/badge/Privacy-Offline-success" alt="Offline">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPL--3.0--or--later-blue" alt="License"></a>
</p>

---

## Contents

- [Overview](#overview)
- [Features](#features)
- [User interface](#user-interface)
- [Download](#download)
- [Installation](#installation)
- [Speech models](#speech-models)
- [How it works](#how-it-works)
- [Data and privacy](#data-and-privacy)
- [Platform support](#platform-support)
- [Development](#development)
- [Windows packaging](#windows-packaging)
- [Project structure](#project-structure)
- [Licensing](#licensing)

## Overview

Taypza turns spoken words into text and progressively inserts recognized speech into the application you're working in. Speech recognition runs locally through the official TinyASR engine; cloud transcription is not required.

The project focuses on fast voice typing, a compact interface, user-managed models, and predictable handling of the text-entry target.

## Features

### Offline speech recognition

- Local speech processing using TinyASR.
- No cloud transcription service required.
- Audio is held in a bounded in-memory queue and is not written to disk.
- Speech models are managed by the user and are not downloaded at startup.

### Persian and English

The language selector provides three modes:

| Mode | Behavior |
|---|---|
| Auto | Detects Persian or English using the offline `tinylid` model. |
| فارسی | Selects Persian recognition. |
| English | Selects English recognition. |

Automatic detection uses TinyASR's `tinylid_detect` API and candidate-confidence results. It evaluates an initial 2.4-second audio window, then checks additional windows every 0.6 seconds up to 4.5 seconds. The confidence thresholds are conservative heuristics; actual accuracy depends on microphone quality, speech duration, background noise, and the supplied model.

Auto detection does not make one recognition session bilingual. Switching languages inside a single utterance requires a future multilingual or segmented-recognition design.

### Progressive text insertion

On Windows, Taypza inserts finalized speech progressively:

- Sends Unicode keyboard input in four-rune batches.
- Uses a short inter-batch cadence.
- Preserves TinyASR word boundaries.
- Keeps punctuation and no-space join tokens attached to the preceding word.
- Uses one ordered background worker so insertion timing does not block audio processing.

If synthetic keyboard input is blocked, Taypza can fall back to word-wise clipboard insertion while restoring the previous clipboard, followed by focused-control `WM_CHAR` messages.

Behavior varies by target application. Elevated applications, protected fields, custom-rendered editors, and applications that reject synthetic input may prevent insertion. Taypza cannot guarantee identical typing behavior in every application.

### Keyboard shortcuts

Windows default shortcuts:

| Shortcut | Action |
|---|---|
| `Ctrl+Shift+Space` | Toggle dictation: start, then stop/finalize |
| `Ctrl+Shift+F11` | Dedicated stop shortcut |

### Focus-aware workflow

Taypza captures the foreground target when dictation starts. It preserves existing user edits and avoids redirecting recognized text if the foreground application changes.

The floating Windows widget uses non-activating window behavior intended to reduce unwanted focus changes. Exact behavior can vary across Windows and WebView2 versions.

## User interface

The embedded interface is a compact floating widget of approximately **320 × 130 px**. It contains only:

- Microphone and recording status.
- Animated real-time waveform.
- Auto / فارسی / English language selector.

The design avoids a large dashboard and keeps voice input accessible without occupying unnecessary screen space.

## Download

### Windows 10/11 — x64

**Installer**

[Download Taypza Setup 0.1.0](https://github.com/nimafesahat/taypza/releases/latest/download/Taypza-Setup-0.1.0-win-x64.exe)

The NSIS installer provides per-user installation, Start Menu and Desktop shortcuts, an uninstaller, and the Microsoft Edge WebView2 Evergreen bootstrapper.

**Portable edition**

[Download Taypza Portable 0.1.0](https://github.com/nimafesahat/taypza/releases/latest/download/Taypza-Portable-0.1.0-win-x64.zip)

The portable ZIP contains the application executable, VBS launcher, instructions, license, and a local data directory. Its settings and models are kept separately from an installed copy.

[Browse all GitHub releases](https://github.com/nimafesahat/taypza/releases)

> The direct download links above assume that the `v0.1.0` GitHub Release contains assets with these exact filenames. If the release asset names change, update the links accordingly.

### WebView2 requirement

Taypza's Windows interface requires Microsoft Edge WebView2 Runtime. The installer attempts to install or update the runtime using Microsoft's Evergreen bootstrapper. If that process fails, install the runtime manually:

[Download Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)

## Installation

### Windows installer

1. Download `Taypza-Setup-0.1.0-win-x64.exe` from the Releases page.
2. Run the installer and follow the setup steps.
3. If WebView2 installation fails, install the runtime using Microsoft's official link above.
4. Launch Taypza from the Start Menu or Desktop shortcut.
5. Install and configure the required speech models as described below.

The installer uses a per-user installation directory and is designed not to require administrator privileges.

### Portable edition

1. Download the portable ZIP archive.
2. Extract it to a directory where you have write permission.
3. Run `Run-Taypza.vbs`.
4. Install and configure the required speech models.
5. Launch Taypza from the extracted directory.

The portable launcher sets `TAYPZA_DATA_DIR` to its local `data` directory.

## Speech models

Speech model files are intentionally **not bundled** with application releases. They have separate distribution terms and must be obtained and installed by the user.

The default model directory contains:

| File | Purpose |
|---|---|
| `en-fa.tzf` | TinyASR speech recognition model |
| `silero_vad.onnx` | Voice activity detection |
| `tinylid.bin` | Automatic language detection |

Follow `README-models.txt` in the installer or `README.txt` in the portable archive. Detailed build and model instructions are also documented in [docs/native-build.md](docs/native-build.md).

## How it works

Taypza captures mono 16 kHz float32 microphone audio and streams it to the TinyASR engine.

Recognition output is handled as two distinct types:

- **Live hypotheses:** Temporary results that may be replaced as more audio becomes available.
- **Finalized text:** Confirmed results ready for text insertion.

On Windows, finalized text is sent through an ordered insertion worker. This keeps text-insertion timing separate from audio capture and recognition.

On Linux, microphone capture, recognition, and the preview/committed UI use the same engine. Global hotkeys and foreground text injection are Windows-only at present.

## Data and privacy

Taypza processes audio locally. Microphone audio is kept in a bounded in-memory queue and is not written to disk.

Default per-user data locations:

| Platform | Location |
|---|---|
| Linux | `~/.config/Taypza` or `$XDG_CONFIG_HOME/Taypza` |
| Windows | `%AppData%\Taypza` |

The data root can be overridden with `TAYPZA_DATA_DIR`. The legacy `VOXTYPE_DATA_DIR` variable is accepted as a fallback.

### Migration

At startup, Taypza performs a copy-only migration from legacy `VoiceType` and `voxtype` data directories, including applicable configuration, cache, and Linux XDG data locations.

The migration:

- Copies `settings.json` and model files.
- Does not modify or delete legacy directories.
- Does not overwrite existing Taypza files.
- Can safely skip files already copied if a previous migration was interrupted.

### Environment variables

The application supports these model overrides:

- `TAYPZA_TINYASR_MODEL`
- `TAYPZA_TINYASR_VAD`
- `TAYPZA_TINYASR_LANGUAGE`
- `TAYPZA_TINYLID_MODEL`

Legacy `VOXTYPE_*` aliases are also supported where applicable. See [docs/native-build.md](docs/native-build.md) for the full environment-variable reference.

## Platform support

| Capability | Windows | Linux |
|---|---:|---:|
| Desktop interface | Yes | Yes |
| Microphone capture | Yes | Yes |
| Offline TinyASR recognition | Yes | Yes |
| Persian and English modes | Yes | Yes |
| Automatic language detection | Yes | Yes |
| Global keyboard shortcuts | Yes | Not currently |
| Foreground text insertion | Yes | Not currently |

Android support is planned and is not part of the current desktop release.

## Development

### Requirements

The production build requires Go 1.27+, CGO, Rust/Cargo, the Wails v3.2.0 CLI, and a C toolchain. Linux builds also require GTK4 and WebKitGTK 6.0 development dependencies.

Windows cross-build requirements and native build details are documented in [docs/native-build.md](docs/native-build.md).

### Tests

```sh
go test ./...
go test -tags tinyasr ./...
cargo test --manifest-path native/voxtype-asr/Cargo.toml
```

### Build

```sh
task build
```

The build is also available through:

```sh
make build
```

The build pipeline builds the pinned static TinyASR adapter, processes the Rust archive, runs the native-tag Go test suite, regenerates Wails bindings and Windows resources, and produces the platform executable:

| Target | Output |
|---|---|
| Windows | `bin/taypza.exe` |
| Linux | `bin/taypza` |

The Windows executable uses the GUI subsystem and does not open a console window.

## Windows packaging

From WSL2/Ubuntu with the documented Windows cross-build toolchain installed:

```sh
make package-windows
```

To package an existing `bin/taypza.exe` without rebuilding:

```sh
./scripts/package-windows.sh --no-build
```

To override the version:

```sh
TAYPZA_VERSION=0.1.0 ./scripts/package-windows.sh
```

Release artifacts are written to:

```text
dist/windows/
```

Expected files for version `0.1.0`:

```text
Taypza-Setup-0.1.0-win-x64.exe
Taypza-Portable-0.1.0-win-x64.zip
SHA256SUMS.txt
```

The packaging script supports execution from any working directory, uses the repository `VERSION` file by default, creates the NSIS installer and portable ZIP, and generates SHA-256 checksums. The portable archive is packaged reproducibly.

The installer preserves `%APPDATA%\Taypza` when uninstalled. Speech models are not bundled. Code signing is not currently configured, so Windows may display a SmartScreen warning for unsigned releases.

### GitHub Actions releases

The workflow at `.github/workflows/release.yml` builds version tags into draft GitHub Releases. The tag must match the root `VERSION` file. For version `0.1.0`, the tag is:

```text
v0.1.0
```

The workflow is intended to publish the installer, portable archive, and checksum file as release assets.

## Project structure

```text
taypza/
├── assets/
│   └── branding/
├── cmd/
│   └── voxtype/
├── internal/
├── native/
│   ├── tinyasr/
│   └── voxtype-asr/
├── packaging/
│   ├── linux/
│   └── windows/
├── scripts/
├── docs/
├── VERSION
├── Makefile
├── Taskfile.yml
├── README.md
└── LICENSE
```

The internal Go module name `voxtype`, the `cmd/voxtype` package, Wails binding paths, and Rust crate `native/voxtype-asr` are retained for import, binding, and native ABI compatibility.

## Branding and resources

The project's branding assets are maintained in `assets/branding/`, including the SVG logo, standalone symbol, transparent PNG assets, application icon, and multi-size Windows ICO.

Platform packaging resources are maintained in `packaging/windows/` and `packaging/linux/`. Generated Windows `.syso` resource objects are build artifacts and are intentionally not committed.

Regenerate deterministic branding assets and Windows resources with:

```sh
task branding
```

## Licensing

Taypza and the linked TinyASR source are licensed under **GPL-3.0-or-later**.

TinyASR source, its license, and the pinned upstream revision are included under `native/tinyasr/`. Speech models have separate distribution terms and are not included with application releases.

See [LICENSE](LICENSE) and [docs/licensing.md](docs/licensing.md) for details.

---

<p align="center">
  <strong>Taypza — Speak. Type. Done.</strong><br>
  Fast, private, offline speech-to-text.
</p>

<p align="center">
  <a href="https://github.com/nimafesahat/taypza">GitHub Repository</a>
  ·
  <a href="https://github.com/nimafesahat/taypza/releases">Releases</a>
  ·
  <a href="https://github.com/nimafesahat/taypza/issues">Report an Issue</a>
</p>
