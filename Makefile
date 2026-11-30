# Never download a newer Go: everything builds with the local Go 1.24.
export GOTOOLCHAIN := local

.PHONY: build autosplitter test vet cross clean ci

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
	GOOS=windows go build -o /dev/null ./cmd/d2r-igt
	GOOS=darwin go build -o /dev/null ./cmd/d2r-igt
	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o /dev/null ./cmd/d2r-igt-autosplitter

clean:
	rm -f d2r-igt d2r-igt.exe d2r-igt-autosplitter.wasm coverage.out
	rm -rf dist

# Exactly what CI runs.
ci: vet test build cross
