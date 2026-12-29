# VoiceType

VoiceType is an offline-first desktop voice typing app. The Linux app captures mono 16 kHz float32 microphone audio, streams it to the official TinyASR engine, and displays replaceable live hypotheses separately from final recognized text. It does not insert text into other applications yet.

## Development

The Linux production build requires Go 1.27+, CGO, Rust/Cargo, the Wails v3.2.0 CLI, a C toolchain, GTK4, and WebKitGTK 6.0.

```sh
go test ./...
cargo test --manifest-path native/voxtype-asr/Cargo.toml
wails3 build
```

The Wails build compiles the pinned TinyASR source with its C API and links the release library into the production app. See [native build and model setup](docs/native-build.md).

## Models and privacy

TinyASR model packs are stored separately from the executable and must be installed manually. VoiceType never downloads model files during startup. Audio is held in a bounded in-memory queue and is not written to disk by default. See [model setup](docs/native-build.md) for official download instructions and configurable paths.

## Licensing

VoiceType and the linked TinyASR source are GPL-3.0-or-later. TinyASR source, its license, and the pinned upstream revision are included under `native/tinyasr/`. Models have separate repository terms and are not included. See [third-party licensing](docs/licensing.md).
