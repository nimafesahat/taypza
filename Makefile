.PHONY: test fmt build dev
test:
	go test ./...
fmt:
	gofmt -w ./cmd ./internal
build: test
	wails3 build
dev:
	wails3 dev
