.PHONY: build test clean bench-check bench-selftest

build:
	GOCACHE=$${TMPDIR:-/tmp}/dev-loop-go-cache go build -trimpath -o bin/dev-loop-graph-go ./cmd/dev-loop-graph

test: build
	GOCACHE=$${TMPDIR:-/tmp}/dev-loop-go-cache go test ./...
	bash tests/integration.sh

clean:
	rm -f bin/dev-loop-graph-go

# Benchmark harness (see bench/README.md). Mock mode costs nothing.
bench-check:
	python3 bench/check_tasks.py

bench-selftest:
	python3 bench/selftest.py
