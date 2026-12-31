.PHONY: test fmt branding build dev package-windows

test:
	go test ./...

fmt:
	gofmt -w ./cmd ./internal ./tools

branding:
	go run ./tools/brandgen
	./scripts/windows-syso.sh

# Taskfile.yml is the authoritative native build pipeline. The old `wails3
# build` shortcut omitted the TinyASR/CGO static library, native build tag,
# generated bindings, and the Windows GUI subsystem linker flag.
build:
	@command -v task >/dev/null 2>&1 || { echo "Task runner is required; install github.com/go-task/task/v3/cmd/task"; exit 127; }
	task build

dev:
	@command -v task >/dev/null 2>&1 || { echo "Task runner is required; install github.com/go-task/task/v3/cmd/task"; exit 127; }
	task dev

# Build the Windows x64 release into dist/windows/ (NSIS installer + portable ZIP).
package-windows:
	./scripts/package-windows.sh
