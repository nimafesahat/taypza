.PHONY: test fmt branding build dev
test:
	go test ./...
fmt:
	gofmt -w ./cmd ./internal ./tools
branding:
	go run ./tools/brandgen
	wails3 generate syso -arch amd64 -icon assets/branding/taypza.ico -manifest packaging/windows/taypza.exe.manifest -info packaging/windows/info.json -out cmd/voxtype/taypza_windows_amd64.syso
build: test
	wails3 build
dev:
	wails3 dev
