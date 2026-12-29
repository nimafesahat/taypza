# Windows native backends

## Current implementation

The Windows hotkey manager is independent of Wails. A dedicated goroutine is
locked to one OS thread, creates that thread's Win32 message queue, registers
the configured Start and Stop shortcuts with `RegisterHotKey`, handles
`WM_HOTKEY` via `GetMessageW`, and unregisters both shortcuts before shutdown.
Shortcut registration errors are returned with the conflicting shortcut.

The defaults are `Ctrl+Shift+Space` to start and `Ctrl+Shift+F11` to stop.
They can be changed with `VOXTYPE_START_HOTKEY` and `VOXTYPE_STOP_HOTKEY`.
Supported modifiers are Ctrl, Alt, Shift, and Win. Supported keys are letters,
digits, Space, Escape, Enter, Tab, and F1 through F24 except F12. The two
shortcuts must differ. Windows itself can reserve other combinations, in which
case startup reports the registration error.

On Start, the service captures the foreground window handle and a session
generation. On every final TinyASR commit, the Windows injector checks that the
captured handle is still a valid foreground window and sends UTF-16 keyboard
events with `SendInput` and `KEYEVENTF_UNICODE`. It does not activate or focus a
window. Partial hypotheses never reach the injector. Each commit is sent at
the target's current caret, so VoiceType does not restore an old selection or
replace user edits. A focus change is reported as an insertion error and is
not retried into another application.

Windows 11 Notepad (`RichEditD2DPT`) repeats or drops characters when
`KEYEVENTF_UNICODE` events arrive in a burst, so the injector sends one
character per `SendInput` call with a 10 ms gap and re-checks the foreground
window before every character. The interactive verification below covers
Persian, English, punctuation, spaces, and manual editing in Chrome, Notepad,
and VS Code.

The Windows audio source is a separate `windows && cgo` implementation of the
existing `audio.Source` interface. It uses the already-present `malgo`
dependency, whose miniaudio backend selects WASAPI on Windows, and requests
mono float32 at 16 kHz in 320-frame callbacks. Linux capture remains in
`source_linux.go`. Windows builds without cgo select an explicit unsupported
capture source. WASAPI float conversion/resampling can overshoot `[-1, 1]`
slightly (observed `1.019942` on Stereo Mix loopback), which TinyASR rejects;
`Recorder` clamps finite samples to `[-1, 1]` before recognition while leaving
NaN and infinity for the ASR validation to reject (`TestRecorderClampsFiniteOutOfRangeSamples`).

TinyASR now has a Windows CGo adapter with the same Go-facing `Engine` API as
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
changes (see [Windows 11 interactive verification results](#windows-11-interactive-verification-results-2026-12-29)).
Hotkey registration-conflict behavior and UIPI/elevated-app injection remain
untested.

The cross-build used the GNU ABI throughout: MinGW GCC for CGo and Rust target
`x86_64-pc-windows-gnu`. The MSVC Rust target must not be substituted without
changing the CGo toolchain and link configuration. Exact native build
requirements and commands are in [native-build.md](native-build.md).

## Native Windows 11 verification procedure

1. Install the GNU/MinGW toolchain listed in [native-build.md](native-build.md),
   set `CC="sh $PWD/scripts/windows-mingw-cc"` and
   `CXX=x86_64-w64-mingw32-g++`, then run `wails3 build -tags tinyasr`. Install
   the official model files outside the binary and set `VOXTYPE_TINYASR_MODEL`
   and `VOXTYPE_TINYASR_VAD`.
2. Set `VOXTYPE_START_HOTKEY` and `VOXTYPE_STOP_HOTKEY` to non-conflicting
   combinations, launch VoiceType, and confirm startup reports any shortcut
   conflict instead of continuing silently.
3. Focus an editable text field in Notepad, then use Start while VoiceType is
   unfocused. Confirm recording starts and Notepad remains focused. Speak
   Persian and English; verify only final commits are inserted and partials
   remain in VoiceType's preview.
4. Edit already inserted text manually while dictation remains active. Produce
   another final commit and confirm it is inserted at the current caret without
   replacing the edit. Test punctuation, spaces, and a multiline-capable edit
   control with newline input.
5. Switch focus to a different application during a session. Confirm VoiceType
   reports the focus-change insertion error and does not send the commit to
   the newly focused application. Use Stop and confirm pending audio is
   drained and final text is retained.
6. Exit VoiceType and confirm both shortcuts can immediately be registered by
   another process. Repeat with `VOXTYPE_AUDIO_HARDWARE_TEST=1` to exercise the
   default WASAPI microphone and verify device errors and shutdown.

## Native Windows real-model verification

From an MSYS2 MinGW64 shell with the model files and the two public-domain
speech fixtures in `C:\voxtype-test-audio\fa.wav` and `en.wav`, run:

```sh
mkdir -p /c/voxtype-test-audio
curl -L --fail 'https://commons.wikimedia.org/wiki/Special:FilePath/LL-Q9168%20(fas)-Darafsh-%DA%A9%D8%A7%D8%B1%D9%85%D9%86%D8%AF.wav' -o /c/voxtype-test-audio/fa.wav
curl -L --fail 'https://commons.wikimedia.org/wiki/Special:FilePath/LL-Q1860%20(eng)-Rho9998-wikisphere.wav' -o /c/voxtype-test-audio/en.wav
export CC="sh $PWD/scripts/windows-mingw-cc"
export CXX=x86_64-w64-mingw32-g++
export VOXTYPE_TINYASR_REAL_TEST=1
export VOXTYPE_TINYASR_TEST_AUDIO_DIR=/c/voxtype-test-audio
export VOXTYPE_TINYASR_MODEL="$APPDATA/voxtype/models/en-fa.tzf"
export VOXTYPE_TINYASR_VAD="$APPDATA/voxtype/models/silero_vad.onnx"
go test -tags tinyasr -run 'TestWindowsExecutableHasNoTextBaseRelocations|TestNativeEngineLoadModel|TestRealTinyASRModel' -v ./internal/asr
```

If the models are installed under a different directory (for example
`%LOCALAPPDATA%\VoiceType\models`), set `VOXTYPE_TINYASR_MODEL` and
`VOXTYPE_TINYASR_VAD` to those files explicitly.

This must pass for both `fa` and `en`, including partial events and final
commits, before claiming real-model inference on Windows. The separate
`VOXTYPE_AUDIO_HARDWARE_TEST=1` test verifies that WASAPI returns 320-frame
chunks; the manual Notepad procedure above is still required to verify
microphone-to-text and Unicode insertion in the foreground Windows application.

## Windows 11 interactive verification results (2026-12-29)

Environment: Windows 11 Pro build 26300, interactive session 5, standard
(non-admin, `elev=0`) user `NIMA\Nima`; model files in
`C:\Users\Nima\AppData\Local\VoiceType\models\`; production executable
`C:\Users\Nima\AppData\Local\Temp\voxtype-prod.exe` launched as PID 21036,
main window HWND 6620530, WebView2 log `[WebView2] Environment created
successfully`. Final production `bin/voxtype.exe` was built 2026-12-29
10:53:30, size 12,874,752 bytes, PE linker version 14.0 (LLVM lld).

### Defects found and fixed during interactive verification

1. **WASAPI float overshoot broke live recognition.**
   Stereo Mix loopback produced finite samples slightly above 1.0 (observed
   maximum `1.019942`), and the production app surfaced
   `TinyASR error: invalid TinyASR sample at index 61: must be finite and in
   [-1, 1]`. `internal/audio/recorder.go` now clamps finite samples to
   `[-1, 1]` at the recorder boundary; NaN/Inf are still rejected by ASR
   validation. Regression test:
   `TestRecorderClampsFiniteOutOfRangeSamples` (`internal/audio/recorder_test.go`).
2. **Windows 11 Notepad corrupted rapid Unicode injection.**
   A burst of `KEYEVENTF_UNICODE` events (or characters spaced only 5 ms
   apart) made Notepad's `RichEditD2DPT` repeat/drop characters (`Wikis
   .....`, `abc iiiiiiiiiiiiii`, `Wikis air.`, `Wikis iir.`). Chrome and VS
   Code accepted the same stream. `internal/injection/system_windows.go` now
   sends one UTF-16 code unit per `SendInput` call with a 10 ms gap and
   re-checks that the captured window is still foreground before every
   character. Diagnostic Go injection into Notepad was exact at 8–20 ms and
   still corrupt at 5 ms; 10 ms was chosen for margin. Verified exact in
   Notepad, Chrome, and VS Code.

### Test matrix

| Item | Result | Evidence / notes |
| --- | --- | --- |
| Production build with LLVM lld wrapper | PASS | `bin/voxtype.exe`, size 12,874,752, linker 14.0, copied to Windows Temp and launched. |
| Windows native startup crash fix | PASS | App launched and stayed responsive; `TestWindowsExecutableHasNoTextBaseRelocations` passed. |
| Native Windows model load | PASS | `TestNativeEngineLoadModel` passed (0.27 s). |
| Native Windows real-model inference (fa/en, pauses, longer speech) | PASS | `TestRealTinyASRModel` passed all 4 cases; Persian `"کارمند"`, English `"Wiki's fair."`, pauses/longer `"کارمند ..."`; native log `windows_asr_final.log`. |
| Global Start/Stop hotkeys (`Ctrl+Shift+Space`, `Ctrl+Shift+F11`) while another app is focused | PASS | All interactive runs started via Start hotkey (`Recording microphone`, `TinyASR listening · 16000 Hz mono`) and ended via Stop hotkey (`Microphone idle`, button `Start microphone`) with Chrome/Notepad/VS Code foreground. |
| WASAPI capture — Stereo Mix loopback speech source | PASS | Real WASAPI capture endpoint enabled/default for test; `en_fixed.wav` produced partials `We can`/`Wikis face.` and commit `Wikis fair.`; after clamp fix no invalid-sample error. |
| WASAPI capture — physical Realtek microphone | PASS | Physical endpoint `{0.0.1.00000000}.{7adc6025-d032-475f-9965-d93d79553114}` set default; capture diag while speakers played `long_en.wav` at render volume 1.0 measured `maxAbs=0.7137708`; production app produced partials (`Who is an internal.`, `All the entire battlementation.`), and its Stop-drained final commit was inserted into Chrome. Transcript is garbled because the speech source was speaker-to-microphone acoustic playback, not direct speech; clean recognition was verified through Stereo Mix. |
| English dictation through production app | PASS | Chrome: committed `Wik is fair.` → textarea exact; Notepad: committed `Wikis fair.` → `RichEditD2DPT` exact; VS Code untitled editor: committed `Wik is fair.` → clipboard exact. |
| Persian dictation through production app | PASS | Language switched while idle by clicking the real UI `Combobox` (`LANGUAGE`) and selecting `فارسی · Persian`; Chrome and Notepad both received exact `کارمند.` (Notepad UIA hex `da a9 d8 a7 d8 b1 d9 85 d9 86 d8 af 2e`). |
| Insertion into browser (Chrome textarea) | PASS | Verified via CDP `document.getElementById("t").value` equals app committed text for English and Persian. |
| Insertion into Windows 11 Notepad | PASS | Verified via UI Automation `ValuePattern` and UTF-8 hex; exact after 10 ms pacing fix. |
| Insertion into VS Code editor | PASS | New `Untitled-1` tab, injected English, `Ctrl+A`/`Ctrl+C` clipboard matched `Wik is fair.`; tab discarded without saving. |
| Partial hypotheses do not overwrite committed/manual text | PASS | `two_en.wav` into Notepad: commit 1 `Wick is fair.`; partials `Wikis.`/`Wikis fair.`/`Wik is fair.` stayed in preview; manual `[MANUAL]` typed into Notepad while recording/preview active; commit 2 appended; final Notepad `Wick is fair.[MANUAL] Wikis fair.` exactly, app committed `Wick is fair. Wikis fair.`. No partial was injected, manual edit preserved. |
| Focus change during dictation | PASS | Started in Notepad, switched foreground to Chrome 1.4 s into recording (fg samples `[34277776, 199952]`); app surfaced `TinyASR error: insert committed text: focused application changed during dictation`; Chrome remained empty and Notepad remained empty; app retained committed text. |
| UIPI / elevated application injection | NOT TESTED | Test user is a non-admin standard user (`isAdmin=False`) and no elevated windows existed. Documented expectation: Windows UIPI blocks a medium-integrity process's `SendInput` to a high-integrity/elevated window (`ERROR_ACCESS_DENIED`); VoiceType should report the insertion error and keep committed text. Requires a manual test from an admin session with an elevated target (for example elevated Notepad). |
| Hotkey registration conflict reporting | NOT TESTED | Not exercised interactively in this pass. |
| Clean app exit and immediate hotkey re-registration by another process | NOT TESTED | Test instance was stopped with `Stop-Process -Force` during cleanup; graceful shutdown/registration handoff was not exercised. |
| Linux regression suite | PASS | `go test -count=1 ./...`, `go test -count=1 -tags tinyasr ./...`, `cargo test --manifest-path native/voxtype-asr/Cargo.toml` (5/5), `go vet ./...`, `gofmt -l ./cmd ./internal` clean. |
| Windows cross-compilation of all test packages with lld | PASS | `go test -exec /bin/true -tags tinyasr ./...` succeeded for all 9 packages. |

### Exact commands

Build and inspect the final production executable:

```sh
cd /home/nima/Workstation/AI
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
CC="sh $PWD/scripts/windows-mingw-cc" \
CXX=x86_64-w64-mingw32-g++ \
go build -tags "production tinyasr" -trimpath -buildvcs=false \
  -ldflags="-w -s" -o bin/voxtype.exe ./cmd/voxtype
x86_64-w64-mingw32-objdump -p bin/voxtype.exe | \
  grep -E 'Time/Date|MajorLinkerVersion|MinorLinkerVersion'
```

Launch the production app on the Windows 11 desktop (from WSL2 interop; the
binary is copied to Windows Temp so `sed`/`setsid` launch it natively):

```sh
cp bin/voxtype.exe /mnt/c/Users/Nima/AppData/Local/Temp/voxtype-prod.exe
cd /mnt/c/Users/Nima/AppData/Local/Temp
WSLENV=VOXTYPE_TINYASR_MODEL:VOXTYPE_TINYASR_VAD:VOXTYPE_TINYASR_LANGUAGE \
VOXTYPE_TINYASR_MODEL='C:\Users\Nima\AppData\Local\VoiceType\models\en-fa.tzf' \
VOXTYPE_TINYASR_VAD='C:\Users\Nima\AppData\Local\VoiceType\models\silero_vad.onnx' \
VOXTYPE_TINYASR_LANGUAGE='en' \
setsid ./voxtype-prod.exe > /tmp/opencode/voxtype-verify.out.log \
  2> /tmp/opencode/voxtype-verify.err.log < /dev/null &
```

Compile and run native Windows tests (WSL interop execution):

```sh
cd /home/nima/Workstation/AI
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
CC="sh $PWD/scripts/windows-mingw-cc" CXX=x86_64-w64-mingw32-g++ \
go test -c -tags tinyasr -o /tmp/opencode/asr_final.test.exe ./internal/asr
cp /tmp/opencode/asr_final.test.exe \
  /mnt/c/Users/Nima/AppData/Local/Temp/asr_final.test.exe

WSLENV=VOXTYPE_TINYASR_MODEL:VOXTYPE_TINYASR_VAD:VOXTYPE_TINYASR_REAL_TEST:VOXTYPE_TINYASR_TEST_AUDIO_DIR \
VOXTYPE_TINYASR_MODEL='C:\Users\Nima\AppData\Local\VoiceType\models\en-fa.tzf' \
VOXTYPE_TINYASR_VAD='C:\Users\Nima\AppData\Local\VoiceType\models\silero_vad.onnx' \
VOXTYPE_TINYASR_REAL_TEST=1 \
VOXTYPE_TINYASR_TEST_AUDIO_DIR='C:\Users\Nima\AppData\Local\Temp' \
/mnt/c/Users/Nima/AppData/Local/Temp/asr_final.test.exe -test.v \
  -test.run 'TestWindowsExecutableHasNoTextBaseRelocations|TestNativeEngineLoadModel|TestRealTinyASRModel'
```

Interactive harness (PowerShell scripts copied to Windows Temp):
`vt_e2e.ps1 -Hwnd <target> -Wav <wav> [-ManualText ...] [-SwitchTo ...]`
focuses the target window, sends the real global hotkeys, optionally types a
manual marker after the first commit or switches focus mid-session, samples
the VoiceType UI via UI Automation, and reports foreground samples plus the
status timeline. Example:

```sh
PS=/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe
$PS -NoProfile -ExecutionPolicy Bypass \
  -File 'C:\Users\Nima\AppData\Local\Temp\vt_e2e.ps1' \
  -Hwnd 199952 -Wav 'C:\Users\Nima\AppData\Local\Temp\en_fixed.wav'
$PS -NoProfile -ExecutionPolicy Bypass \
  -File 'C:\Users\Nima\AppData\Local\Temp\vt_e2e.ps1' \
  -Hwnd 34277776 -Wav 'C:\Users\Nima\AppData\Local\Temp\two_en.wav' \
  -ManualText '[MANUAL]' -ManualKeyMs 20
```

Audio endpoints were toggled with `IPolicyConfig` via
`audio_default.ps1`/`audio_vol.ps1` (Stereo Mix loopback
`{0.0.1.00000000}.{9a599adc-e382-449e-acb0-64aedd8850a0}` during clean speech
tests, then restored to the original physical microphone
`{0.0.1.00000000}.{7adc6025-d032-475f-9965-d93d79553114}` for all capture
roles). Render volume was restored to 0.65 unmuted and the physical capture
endpoint to 1.0 unmuted; the VoiceType language was restored to English · US.

Relevant logs saved under `/tmp/opencode/`:
`e2e_final_chrome_en.json`, `e2e_final_notepad_en.json`,
`e2e_final_vscode_en.json`, `e2e_final_chrome_fa.json`,
`e2e_final_notepad_fa.json`, `e2e_final_notepad_two_manual.json`,
`e2e_final_focus_switch.json`,
`e2e_final_chrome_en_physicalmic.json`,
`e2e_final_chrome_en_physicalmic2.json`,
`e2e_final_chrome_en_physicalmic3.json`, `audiodiag_physicalmic.log`,
`windows_asr_final.log`, `voxtype-verify.out.log`,
`voxtype-verify.err.log`.
