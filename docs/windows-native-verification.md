# Windows native backends and verification

## Current implementation

The Windows hotkey manager is independent of Wails. A dedicated goroutine is
locked to one OS thread, creates that thread's Win32 message queue, registers
the configured Start and Stop shortcuts with `RegisterHotKey`, handles
`WM_HOTKEY` via `GetMessageW`, and unregisters both shortcuts before shutdown.
Shortcut registration errors are returned with the conflicting shortcut.

The defaults are `Ctrl+Shift+Space` to start and `Ctrl+Shift+F11` to stop.
They can be changed with `TAYPZA_START_HOTKEY` and `TAYPZA_STOP_HOTKEY`. The
legacy `VOXTYPE_START_HOTKEY` and `VOXTYPE_STOP_HOTKEY` names are accepted as
fallbacks when the `TAYPZA_*` names are unset or empty (see
[native-build.md](native-build.md#environment-variables-and-legacy-aliases)).
Supported modifiers are Ctrl, Alt, Shift, and Win. Supported keys are letters,
digits, Space, Escape, Enter, Tab, and F1 through F24 except F12. The two
shortcuts must differ. Windows itself can reserve other combinations, in which
case startup reports the registration error.

On Start, the service captures the foreground window handle and a session
generation. On every final TinyASR commit, the Windows injector checks that the
captured handle is still a valid foreground window and never activates or
focuses another window. Partial hypotheses never reach the injector. Each
commit is inserted at the target's current caret, so Taypza does not restore an
old selection or replace user edits. A focus change is reported as an insertion
error and is not retried into another application.

Production injector paths, in order:

1. **Clipboard paste with restore** (fast path): saves all clipboard formats that
   can be preserved safely, writes plain UTF-16 text as `CF_UNICODETEXT`, sends
   `Ctrl+V` through `SendInput`, waits 200 ms for the target to consume it, and
   restores the original clipboard. If the clipboard contains image/GDI formats
   that cannot be preserved safely, or is busy, this path is skipped without
   modifying the clipboard.
2. **Direct `WM_CHAR` posting** (fallback, no clipboard side effects): posts
   each UTF-16 code unit to the foreground window's focused child control after
   verifying the child's root window is the captured target. This is fast and
   exact in Notepad, Chrome, and VS Code, but target processing is asynchronous.
3. **Unicode `SendInput`** (last resort): one UTF-16 code unit per call with a
   10 ms gap and a foreground check per character. This is the proven Notepad
   `RichEditD2DPT`-safe behavior.

Benchmarks on the native Windows 11 host showed why batching `SendInput` alone
is not a fix: Chrome and VS Code accepted a single-batch `SendInput` stream
exactly, but Notepad corrupted bursts of 2, 4, 8, 32, and 1000 characters even
with 10 ms between batches; only one character per `SendInput` with a 10 ms gap
was exact (~84-92 characters/s). The clipboard paste path inserts 100, 500, and
1000 characters exactly in about 0.23 s (the fixed settle/drain time), about
4,400 characters/s for 1,000 characters, while restoring a sentinel clipboard
value. The historical interactive verification below covers Persian, English,
punctuation, spaces, and manual editing in Chrome, Notepad, and VS Code; those
injection paths have now been replaced by the faster paths above.

Language mode defaults to Auto. The service loads the optional `tinylid.bin`
model lazily on the first Auto session, reuses it across sessions, and closes it
on shutdown. The stream buffers the start of speech, runs TinyASR's offline
`tinylid` detector restricted to `en,fa`, emits the chosen language for the UI,
loads the recognizer with that one language, and replays the buffered audio in
order. TinyASR API version 10 requires exactly one language per session, so the
choice is fixed for a session; manual `en` and `fa` overrides remain available.

### Fast injection and auto-language verification (2026-12-29)

Native Windows 11 host (same i5/16 GB machine), real models from
`%AppData%\Taypza\models\` plus the downloaded `tinylid.bin` (4,443,098 bytes).

| Item | Result |
| --- | --- |
| Baseline `SendInput` one character per call + 10 ms | Notepad exact for 98 characters in 1,068-1,167 ms (~84-92 characters/s); 500 characters measured ~5.53 s send time (~90 characters/s); 1,000 characters measured ~11.0 s send time (~91 characters/s). |
| Batched `SendInput` | Chrome and VS Code accepted a single batch exactly (98 characters in 51 ms / 69 ms); Notepad corrupted batch sizes 2, 4, 8, 32, 64, 128, and 1000 even with 10-30 ms pauses. |
| Direct `WM_CHAR` posting | Exact in Notepad, Chrome, and VS Code for 100 characters; Notepad still needs ~2-3 ms per character to process posted messages (1,000 characters applied in ~2.8 s). |
| Production clipboard-paste path | Exact equality in Notepad, Chrome, and VS Code for 100, 500, and 1,000-character English text, Persian-only, mixed Persian-English, and numbers/punctuation (plus emoji and Persian in Notepad); insertion call ~0.23 s and applied ~0.20-0.27 s for all lengths. Clipboard sentinel restored after insertion. |
| Emoji / Unicode | Emoji surrogate pair and Persian text exact in Notepad, Chrome, and VS Code. Notepad stores a pasted newline as CR; the UTF-16 conversion unit test covers surrogate pairs and newlines. |
| Language detection fixtures | `fa.wav`, `en.wav`, trimmed 0.9 s, longer with pauses, and low-noise variants: 8/8 real-audio cases correct at both full length and the 0.8 s window (16/16 predictions); confidence 0.53-0.99, latency 6-9 ms per 0.8 s buffer and 45-52 ms for a 6 s buffer; model load ~43-65 ms. |
| Auto end-to-end (real model) | Persian `fa.wav` selected `fa` and committed `کارمند`; English `en.wav` selected `en` and committed `Wiki's fair.` (verified on Linux and with the native Windows test executable linked by lld). |
| Regression commands | `go test -count=1 ./...`, `go test -count=1 -tags tinyasr ./...`, `go vet ./...`, Rust tests (5/5), Windows cross-build of all test packages and a native Windows test executable with `scripts/windows-mingw-cc` and `lld`, plus Linux (`taypza-linux`) and Windows (`taypza.exe`, 13,135,872 bytes) production builds. |
| Limitations | One language per session (TinyASR API v10); mixed-language speech cannot switch per sentence. Very short/noisy speech below the confidence threshold falls back to the previous confident language or English. Clipboard paste assumes the target supports `Ctrl+V`; the `WM_CHAR`/`SendInput` fallbacks cover other controls. |

The Windows audio source is a separate `windows && cgo` implementation of the
existing `audio.Source` interface. It uses the already-present `malgo`
dependency, whose miniaudio backend selects WASAPI on Windows, and requests
mono float32 at 16 kHz in 320-frame callbacks. Linux capture remains in
`source_linux.go`. Windows builds without cgo select an explicit unsupported
capture source. WASAPI float conversion/resampling can overshoot `[-1, 1]`
slightly (observed `1.019942` on Stereo Mix loopback), which TinyASR rejects;
`Recorder` clamps finite samples to `[-1, 1]` before recognition while leaving
NaN and infinity for the ASR validation to reject (`TestRecorderClampsFiniteOutOfRangeSamples`).

TinyASR has a Windows CGo adapter with the same Go-facing `Engine` API as
Linux and a Rust static library built for `x86_64-pc-windows-gnu`. The Windows
adapter links the exact target archive and Rust's reported native system
libraries. Rust still owns the TinyASR model and session; PCM input is borrowed
for each synchronous call, while response JSON is copied into Go-owned memory
before the Rust response can expire. Partial, commit, replacement, error, and
cleanup handling uses the shared Go stream/service pipeline.

## Windows linker requirement and WSL2 verification boundary

Windows binaries built with Rust's `x86_64-pc-windows-gnu` target must be linked
with LLVM `lld`. GNU ld 2.41 resolves Rust's `IMAGE_REL_AMD64_SECREL` TLS-offset
relocations to the right offsets, but also emits `IMAGE_REL_BASED_HIGHLOW` base
relocations at those `.text` locations. When ASLR relocates the image, the
Windows loader adds the load delta to the TLS displacement and the first Rust
TLS access faults with `0xc0000005`. The shared build uses
`scripts/windows-mingw-cc` (with `scripts/windows-lld.specs`) to keep MinGW GCC
for compilation and libraries while linking through `ld.lld`; see
[native-build.md](native-build.md). `TestWindowsExecutableHasNoTextBaseRelocations`
checks the native test executable for any HIGHLOW base relocations in executable
sections.

WSL2 was equipped with the Rust `x86_64-pc-windows-gnu` standard library and an
extracted Ubuntu MinGW-w64 GCC 13.2 POSIX/binutils 2.41.90 toolchain. With Go
1.27.4 and Rust 1.101.0, this command cross-compiles all package test binaries
with the Windows cgo audio and TinyASR adapters selected:

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
CC="sh $PWD/scripts/windows-mingw-cc" \
CXX=x86_64-w64-mingw32-g++ \
go test -exec /bin/true -tags tinyasr ./...

CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER="$PWD/scripts/windows-mingw-cc" \
cargo test --no-run --target x86_64-pc-windows-gnu \
  --manifest-path native/voxtype-asr/Cargo.toml
```

`/bin/true` only checks compilation and linking. In this environment WSL
interop can additionally execute the resulting Windows test binary natively on
the Windows 11 host. Native model loading is covered by
`TestNativeEngineLoadModel` (no frontend, hotkey, or microphone), and real
Persian/English inference is covered by `TestRealTinyASRModel` below.
Interactive Windows 11 verification has exercised WASAPI capture, Start/Stop
hotkeys, `SendInput` into Chrome, Notepad, and VS Code, manual edits, and focus
changes. That behavioral matrix was verified on the pre-rebrand build; the
Taypza rebrand build was separately launched and verified for its window
metadata, icon, light/dark UI, migration, and graceful exit. Hotkey
registration-conflict behavior, UIPI/elevated-app injection, and immediate
cross-process hotkey re-registration after exit remain untested.

The cross-build used the GNU ABI throughout: MinGW GCC for CGo and Rust target
`x86_64-pc-windows-gnu`. The MSVC Rust target must not be substituted without
changing the CGo toolchain and link configuration. Exact native build
requirements and commands are in [native-build.md](native-build.md).

## Native Windows 11 verification procedure

1. Install the GNU/MinGW toolchain listed in [native-build.md](native-build.md),
   set `CC="sh $PWD/scripts/windows-mingw-cc"` and
   `CXX=x86_64-w64-mingw32-g++`, then run `wails3 task build` (or `task build`).
   Install the official model files outside the binary. The default paths are
   under `%APPDATA%\Taypza\models`; legacy `VoiceType`/`voxtype` model folders
   are copied there at startup. You can also set `TAYPZA_TINYASR_MODEL` and
   `TAYPZA_TINYASR_VAD` explicitly (legacy `VOXTYPE_*` aliases still work).
2. Set `TAYPZA_START_HOTKEY` and `TAYPZA_STOP_HOTKEY` to non-conflicting
   combinations, launch Taypza, and confirm startup reports any shortcut
   conflict instead of continuing silently.
3. Focus an editable text field in Notepad, then use Start while Taypza is
   unfocused. Confirm recording starts and Notepad remains focused. Speak
   Persian and English; verify only final commits are inserted and partials
   remain in Taypza's preview.
4. Edit already inserted text manually while dictation remains active. Produce
   another final commit and confirm it is inserted at the current caret without
   replacing the edit. Test punctuation, spaces, and a multiline-capable edit
   control with newline input.
5. Switch focus to a different application during a session. Confirm Taypza
   reports the focus-change insertion error and does not send the commit to
   the newly focused application. Use Stop and confirm pending audio is
   drained and final text is retained.
6. Exit Taypza and confirm both shortcuts can immediately be registered by
   another process. Repeat with `TAYPZA_AUDIO_HARDWARE_TEST=1` to exercise the
   default WASAPI microphone and verify device errors and shutdown.

## Native Windows real-model verification

From an MSYS2 MinGW64 shell with the model files and the two public-domain
speech fixtures in `C:\taypza-test-audio\fa.wav` and `en.wav`, run:

```sh
mkdir -p /c/taypza-test-audio
curl -L --fail 'https://commons.wikimedia.org/wiki/Special:FilePath/LL-Q9168%20(fas)-Darafsh-%DA%A9%D8%A7%D8%B1%D9%85%D9%86%D8%AF.wav' -o /c/taypza-test-audio/fa.wav
curl -L --fail 'https://commons.wikimedia.org/wiki/Special:FilePath/LL-Q1860%20(eng)-Rho9998-wikisphere.wav' -o /c/taypza-test-audio/en.wav
export CC="sh $PWD/scripts/windows-mingw-cc"
export CXX=x86_64-w64-mingw32-g++
export TAYPZA_TINYASR_REAL_TEST=1
export TAYPZA_TINYASR_TEST_AUDIO_DIR=/c/taypza-test-audio
export TAYPZA_TINYASR_MODEL="$APPDATA/Taypza/models/en-fa.tzf"
export TAYPZA_TINYASR_VAD="$APPDATA/Taypza/models/silero_vad.onnx"
go test -tags tinyasr -run 'TestWindowsExecutableHasNoTextBaseRelocations|TestNativeEngineLoadModel|TestRealTinyASRModel' -v ./internal/asr
```

If the models are installed under a different directory (for example the
historical `%LOCALAPPDATA%\VoiceType\models`), set
`TAYPZA_TINYASR_MODEL` and `TAYPZA_TINYASR_VAD` to those files explicitly. The
legacy `VOXTYPE_TINYASR_*` names are accepted as fallbacks when the `TAYPZA_*`
equivalents are unset or empty.

This must pass for both `fa` and `en`, including partial events and final
commits, before claiming real-model inference on Windows. The separate
`TAYPZA_AUDIO_HARDWARE_TEST=1` test verifies that WASAPI returns 320-frame
chunks; the manual Notepad procedure above is still required to verify
microphone-to-text and Unicode insertion in the foreground Windows application.

## Windows 11 verification results (2026-12-29)

Environment: Windows 11 Pro build 26300, interactive session 5, standard
(non-admin, `elev=0`) user `NIMA\Nima`. WSL2 interop was used to build and run
the Windows artifacts.

### Taypza rebrand verification

| Item | Result | Evidence / notes |
| --- | --- | --- |
| Production Windows build with LLVM lld wrapper | PASS | `bin/taypza.exe`, 13,087,232 bytes, PE32+ x86-64, linker 14.0 (LLVM lld via `scripts/windows-mingw-cc`), SHA-256 `1e1f9b7d3fd5d2fdf0d4c2bc023595feed647137505bf575c78bae03ef1e5386`. |
| Branded Windows resources and file properties | PASS | `cmd/voxtype/taypza_windows_amd64.syso` generated with `wails3 generate syso`; `TestWindowsResourceFileContainsIconAndTaypzaMetadata` passed. Icon resource type `3` includes 16/24/32/48/64/128/256 px images and group icon ID `3` matches Wails' `NewIconFromResource(..., 3)`. PowerShell `VersionInfo`: ProductName `Taypza`, FileDescription `Taypza — Speak. Type. Done.`, OriginalFilename `taypza.exe`, FileVersion/ProductVersion `0.1.0.0`, CompanyName `Taypza`, LegalCopyright `Copyright (C) 2026 Taypza contributors. GPL-3.0-or-later.`, Comments `Fast, private, offline speech-to-text.` |
| App launch, title, and icon | PASS | Final `C:\Users\Nima\AppData\Local\Temp\taypza-verify.exe` launched as PID 25120 (first migration run PID 31824), title `Taypza`, 900×650 main window responsive, log `[WebView2] Environment created successfully`, title-bar icon visibly the purple/blue Taypza mark. |
| Light UI, dark theme toggle, and initial scroll fix | PASS | Screenshots verified light default with logo/branding/tagline over the purple-blue palette, and the Settings button toggles the dark navy palette with readable contrast. During verification the WebView2 page initially opened scrolled to the bottom; `app.js` now resets scroll to the top on load and the relaunch opened at scroll percent `0` with the header/logo visible. |
| Legacy model migration on first launch | PASS | With no `%APPDATA%\Taypza` directory present, first launch logged `Taypza migrated 2 legacy data file(s); legacy directories were left untouched`, copied `%LOCALAPPDATA%\VoiceType\models\en-fa.tzf` and `silero_vad.onnx` to `%APPDATA%\Taypza\models`, and created WebView2 data under `%APPDATA%\Taypza\webview2`. SHA-256 of copied files matched the legacy originals; legacy files remained present and unchanged. |
| Repeat launch and no-clobber behavior | PASS | Second launch logged only the WebView2 line (no migration message), reused `%APPDATA%\Taypza\models`, and opened normally. Unit tests additionally cover existing-data preservation, first-source precedence, interrupted temp files, symlink skipping, and env overrides. |
| Graceful shutdown | PASS | Closing the window via `CloseMainWindow()` exited cleanly. Immediate hotkey re-registration by another process was not exercised. |
| Native Windows real-model inference with migrated default model path | PASS | Final Windows test binary built with lld passed `TestWindowsExecutableHasNoTextBaseRelocations` and `TestRealTinyASRModel` (4/4: Persian `"کارمند"`, English `"Wiki's fair."`, pauses, longer speech) using the default `%APPDATA%\Taypza\models` populated by migration and the new `TAYPZA_TINYASR_REAL_TEST`/`TAYPZA_TINYASR_TEST_AUDIO_DIR` variables. |
| Windows cross-build of all test packages | PASS | `go test -exec /bin/true -tags tinyasr ./...` succeeded for all 12 packages (including new `internal/appdata` and `internal/envconfig`), and `cargo test --no-run --target x86_64-pc-windows-gnu` succeeded with the lld linker wrapper. |
| Linux regression suite and build task | PASS | `go test -count=1 ./...`, `go test -count=1 -tags tinyasr ./...`, `cargo test --manifest-path native/voxtype-asr/Cargo.toml` (5/5), `go vet ./...`, `gofmt -l ./cmd ./internal ./tools` clean, and `wails3 task build` produced `bin/taypza`. |

### Historical pre-rebrand Windows verification

The following matrix was verified before the rebrand on the VoiceType build
(`bin/voxtype.exe`, 12,874,752 bytes) using model files in
`%LOCALAPPDATA%\VoiceType\models` and legacy `VOXTYPE_*` variables. It remains
the behavioral evidence for the audio, TinyASR, hotkey, and injection code that
the rebrand did not change. The production executable then was
`C:\Users\Nima\AppData\Local\Temp\voxtype-prod.exe` launched as PID 21036,
main window HWND 6620530, WebView2 log `[WebView2] Environment created
successfully`, built 2026-12-29 10:53:30.

#### Defects found and fixed during the historical interactive verification

1. **WASAPI float overshoot broke live recognition.**
   Stereo Mix loopback produced finite samples slightly above 1.0 (observed
   maximum `1.019942`), and the production app surfaced
   `TinyASR error: invalid TinyASR sample at index 61: must be finite and in
   [-1, 1]`. `internal/audio/recorder.go` clamps finite samples to `[-1, 1]`
   at the recorder boundary; NaN/Inf are still rejected by ASR validation.
   Regression test: `TestRecorderClampsFiniteOutOfRangeSamples`
   (`internal/audio/recorder_test.go`).
2. **Windows 11 Notepad corrupted rapid Unicode injection.**
   A burst of `KEYEVENTF_UNICODE` events (or characters spaced only 5 ms
   apart) made Notepad's `RichEditD2DPT` repeat/drop characters. Chrome and VS
   Code accepted the same stream. `internal/injection/system_windows.go` sends
   one UTF-16 code unit per `SendInput` call with a 10 ms gap and re-checks
   that the captured window is still foreground before every character.
   Verified exact in Notepad, Chrome, and VS Code.

#### Historical test matrix

| Item | Result | Evidence / notes |
| --- | --- | --- |
| Production build with LLVM lld wrapper (pre-rebrand) | PASS | Historical `bin/voxtype.exe`, 12,874,752 bytes, linker 14.0, copied to Windows Temp and launched as `voxtype-prod.exe`. |
| Windows native startup crash fix | PASS | App launched and stayed responsive; `TestWindowsExecutableHasNoTextBaseRelocations` passed. |
| Native Windows model load | PASS | `TestNativeEngineLoadModel` passed (0.27 s). |
| Native Windows real-model inference (fa/en, pauses, longer speech) | PASS | `TestRealTinyASRModel` passed all 4 cases; Persian `"کارمند"`, English `"Wiki's fair."`, pauses/longer `"کارمند ..."`; native log `windows_asr_final.log`. |
| Global Start/Stop hotkeys (`Ctrl+Shift+Space`, `Ctrl+Shift+F11`) while another app is focused | PASS | All interactive runs started via Start hotkey (`Recording microphone`, `TinyASR listening · 16000 Hz mono`) and ended via Stop hotkey (`Microphone idle`, button `Start microphone`) with Chrome/Notepad/VS Code foreground. |
| WASAPI capture — Stereo Mix loopback speech source | PASS | Real WASAPI capture endpoint enabled/default for test; `en_fixed.wav` produced partials `We can`/`Wikis face.` and commit `Wikis fair.`; after clamp fix no invalid-sample error. |
| WASAPI capture — physical Realtek microphone | PASS | Physical endpoint `{0.0.1.00000000}.{7adc6025-d032-475f-9965-d93d79553114}` set default; capture diag while speakers played `long_en.wav` at render volume 1.0 measured `maxAbs=0.7137708`; production app produced partials (`Who is an internal.`, `All the entire battlementation.`), and its Stop-drained final commit was inserted into Chrome. Transcript was garbled because the speech source was speaker-to-microphone acoustic playback, not direct speech; clean recognition was verified through Stereo Mix. |
| English dictation through production app | PASS | Chrome: committed `Wik is fair.` → textarea exact; Notepad: committed `Wikis fair.` → `RichEditD2DPT` exact; VS Code untitled editor: committed `Wik is fair.` → clipboard exact. |
| Persian dictation through production app | PASS | Language switched while idle by clicking the real UI `Combobox` (`LANGUAGE`) and selecting `فارسی · Persian`; Chrome and Notepad both received exact `کارمند.` (Notepad UIA hex `da a9 d8 a7 d8 b1 d9 85 d9 86 d8 af 2e`). |
| Insertion into browser (Chrome textarea) | PASS | Verified via CDP `document.getElementById("t").value` equals app committed text for English and Persian. |
| Insertion into Windows 11 Notepad | PASS | Verified via UI Automation `ValuePattern` and UTF-8 hex; exact after 10 ms pacing fix. |
| Insertion into VS Code editor | PASS | New `Untitled-1` tab, injected English, `Ctrl+A`/`Ctrl+C` clipboard matched `Wik is fair.`; tab discarded without saving. |
| Partial hypotheses do not overwrite committed/manual text | PASS | `two_en.wav` into Notepad: commit 1 `Wick is fair.`; partials `Wikis.`/`Wikis fair.`/`Wik is fair.` stayed in preview; manual `[MANUAL]` typed into Notepad while recording/preview active; commit 2 appended; final Notepad `Wick is fair.[MANUAL] Wikis fair.` exactly, app committed `Wick is fair. Wikis fair.`. No partial was injected, manual edit preserved. |
| Focus change during dictation | PASS | Started in Notepad, switched foreground to Chrome 1.4 s into recording (fg samples `[34277776, 199952]`); app surfaced `TinyASR error: insert committed text: focused application changed during dictation`; Chrome remained empty and Notepad remained empty; app retained committed text. |
| UIPI / elevated application injection | NOT TESTED | Test user was a non-admin standard user (`isAdmin=False`) and no elevated windows existed. Documented expectation: Windows UIPI blocks a medium-integrity process's `SendInput` to a high-integrity/elevated window (`ERROR_ACCESS_DENIED`); Taypza reports the insertion error and keeps committed text. Requires a manual test from an admin session with an elevated target (for example elevated Notepad). |
| Hotkey registration conflict reporting | NOT TESTED | Not exercised interactively in this pass. |
| Clean app exit and immediate hotkey re-registration by another process | NOT TESTED then; clean exit PASS in rebrand pass | Historical test instance was stopped with `Stop-Process -Force` during cleanup. The Taypza rebrand pass verified graceful window close; immediate hotkey re-registration by another process remains NOT TESTED. |
| Linux regression suite (pre-rebrand) | PASS | `go test -count=1 ./...`, `go test -count=1 -tags tinyasr ./...`, `cargo test --manifest-path native/voxtype-asr/Cargo.toml` (5/5), `go vet ./...`, `gofmt -l ./cmd ./internal` clean. |
| Windows cross-compilation of all test packages with lld | PASS | `go test -exec /bin/true -tags tinyasr ./...` succeeded for all 9 packages then. |

Historical interactive harness and logs under `/tmp/opencode/` included:
`e2e_final_chrome_en.json`, `e2e_final_notepad_en.json`,
`e2e_final_vscode_en.json`, `e2e_final_chrome_fa.json`,
`e2e_final_notepad_fa.json`, `e2e_final_notepad_two_manual.json`,
`e2e_final_focus_switch.json`,
`e2e_final_chrome_en_physicalmic.json`,
`e2e_final_chrome_en_physicalmic2.json`,
`e2e_final_chrome_en_physicalmic3.json`, `audiodiag_physicalmic.log`,
`windows_asr_final.log`, `voxtype-verify.out.log`,
`voxtype-verify.err.log`. The historical PowerShell harness
`vt_e2e.ps1 -Hwnd <target> -Wav <wav> [-ManualText ...] [-SwitchTo ...]`
focused the target window, sent the real global hotkeys, optionally typed a
manual marker after the first commit or switched focus mid-session, sampled the
app UI via UI Automation, and reported foreground samples plus the status
timeline.

## Exact commands for the Taypza build

Build and inspect the final production executable:

```sh
cd /home/nima/Workstation/AI
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
CC="sh $PWD/scripts/windows-mingw-cc" \
CXX=x86_64-w64-mingw32-g++ \
go build -tags "production tinyasr" -trimpath -buildvcs=false \
  -ldflags="-w -s" -o bin/taypza.exe ./cmd/voxtype
x86_64-w64-mingw32-objdump -p bin/taypza.exe | \
  grep -E 'Time/Date|MajorLinkerVersion|MinorLinkerVersion'
```

Inspect the version properties and launch the production app on the Windows 11
desktop from WSL2 interop. Copying to Windows Temp lets it run natively; with no
model overrides it resolves `%APPDATA%\Taypza\models` after startup migration:

```sh
cp bin/taypza.exe /mnt/c/Users/Nima/AppData/Local/Temp/taypza-verify.exe
cd /mnt/c/Users/Nima/AppData/Local/Temp
setsid ./taypza-verify.exe > /tmp/opencode/taypza-verify.out.log \
  2> /tmp/opencode/taypza-verify.err.log < /dev/null &

/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe -NoProfile -Command \
  '(Get-Item "C:\Users\Nima\AppData\Local\Temp\taypza-verify.exe").VersionInfo | Format-List *'
```

Compile and run native Windows tests through WSL interop:

```sh
cd /home/nima/Workstation/AI
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
CC="sh $PWD/scripts/windows-mingw-cc" CXX=x86_64-w64-mingw32-g++ \
go test -c -tags tinyasr -o /tmp/opencode/asr_final.test.exe ./internal/asr
cp /tmp/opencode/asr_final.test.exe \
  /mnt/c/Users/Nima/AppData/Local/Temp/asr_final.test.exe

WSLENV=TAYPZA_TINYASR_MODEL:TAYPZA_TINYASR_VAD:TAYPZA_TINYASR_REAL_TEST:TAYPZA_TINYASR_TEST_AUDIO_DIR \
TAYPZA_TINYASR_MODEL='C:\Users\Nima\AppData\Roaming\Taypza\models\en-fa.tzf' \
TAYPZA_TINYASR_VAD='C:\Users\Nima\AppData\Roaming\Taypza\models\silero_vad.onnx' \
TAYPZA_TINYASR_REAL_TEST=1 \
TAYPZA_TINYASR_TEST_AUDIO_DIR='C:\Users\Nima\AppData\Local\Temp' \
/mnt/c/Users/Nima/AppData/Local/Temp/asr_final.test.exe -test.v \
  -test.run 'TestWindowsExecutableHasNoTextBaseRelocations|TestNativeEngineLoadModel|TestRealTinyASRModel'
```

For the real-model test the audio directory must contain `fa.wav` and `en.wav`.
If using a pre-migration or custom model location, point
`TAYPZA_TINYASR_MODEL` and `TAYPZA_TINYASR_VAD` at those files explicitly.
