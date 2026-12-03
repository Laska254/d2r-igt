# Never download a newer Go: everything builds with the local Go 1.24.
export GOTOOLCHAIN := local

.PHONY: build autosplitter test vet cross clean ci release

build:
	go build -o d2r-igt ./cmd/d2r-igt

# Auto Splitter for the OBS LiveSplit One plugin.
autosplitter:
	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o d2r-igt-autosplitter.wasm ./cmd/d2r-igt-autosplitter

test:
	go test -race -covermode=atomic -coverprofile=coverage.out ./...

vet:
	go vet ./...
	GOOS=wasip1 GOARCH=wasm go vet ./cmd/d2r-igt-autosplitter

# Compile-check every supported OS and the Auto Splitter.
cross:
	GOOS=linux go build -o /dev/null ./cmd/d2r-igt
	GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/d2r-igt
	GOOS=darwin go build -o /dev/null ./cmd/d2r-igt
	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o /dev/null ./cmd/d2r-igt-autosplitter

# Release files in dist/. VERSION is the tag, e.g. make release VERSION=v0.1.0.
# The code has no cgo, so CGO_ENABLED=0 gives a static binary that runs on any Linux (and on Windows).
VERSION ?= dev

release:
	rm -rf dist
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/d2r-igt-linux-amd64 ./cmd/d2r-igt
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/d2r-igt-windows-amd64.exe ./cmd/d2r-igt
	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -trimpath -o dist/d2r-igt-autosplitter.wasm ./cmd/d2r-igt-autosplitter
	cp LICENSE dist/LICENSE
	cd dist && sha256sum d2r-igt-linux-amd64 d2r-igt-windows-amd64.exe d2r-igt-autosplitter.wasm LICENSE > checksums.txt

clean:
	rm -f d2r-igt d2r-igt.exe d2r-igt-autosplitter.wasm coverage.out
	rm -rf dist

# Exactly what CI runs.
ci: vet test build cross
