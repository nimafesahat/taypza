.PHONY: test fmt branding build dev

test:
	go test ./...

fmt:
	gofmt -w ./cmd ./internal ./tools

branding:
	go run ./tools/brandgen
	wails3 generate syso -arch amd64 -icon assets/branding/taypza.ico -manifest packaging/windows/taypza.exe.manifest -info packaging/windows/info.json -out cmd/voxtype/taypza_windows_amd64.syso

# Taskfile.yml is the authoritative native build pipeline. The old `wails3
# build` shortcut omitted the TinyASR/CGO static library, native build tag,
# generated bindings, and the Windows GUI subsystem linker flag.
build:
	@command -v task >/dev/null 2>&1 || { echo "Task runner is required; install github.com/go-task/task/v3/cmd/task"; exit 127; }
	task build

dev:
	@command -v task >/dev/null 2>&1 || { echo "Task runner is required; install github.com/go-task/task/v3/cmd/task"; exit 127; }
	task dev
