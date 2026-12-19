# VERSION comes from the latest git tag (v0.1.0, or v0.1.0-3-gabc123 after it).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/rmunoz/bookshelf/internal/cli.Version=$(VERSION)

.PHONY: build test install

build:
	go build -ldflags "$(LDFLAGS)" -o bin/bookshelf ./cmd/bookshelf

test:
	go test ./...

# install builds with the version, installs the binary in $GOBIN and, on macOS,
# (re)starts the background web UI so it runs the new version.
install: test
	go install -ldflags "$(LDFLAGS)" ./cmd/bookshelf
	"$$(go env GOBIN | grep . || echo $$(go env GOPATH)/bin)/bookshelf" service install
