.PHONY: build test clean

build:
	GOCACHE=$${TMPDIR:-/tmp}/dev-loop-go-cache go build -trimpath -o bin/dev-loop-graph-go ./cmd/dev-loop-graph

test: build
	GOCACHE=$${TMPDIR:-/tmp}/dev-loop-go-cache go test ./...
	bash tests/integration.sh

clean:
	rm -f bin/dev-loop-graph-go
