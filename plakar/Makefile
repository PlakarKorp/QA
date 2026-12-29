include ../mk/common.mk

.PHONY: all build test install clean

all: build

build:
	GOOS=linux $(GO) build -o bin/ ./cmd/...

test:
	$(GO) vet ./...
	$(GO) test ./...

qa: test

# Sets up this machine. Linux with systemd, as root. See README.md.
install:
	rig/install.sh

# Only a machine that went through `make install` can run the benchmark, so
# `make bench` at the top of the repository skips the others.
bench:
	@if command -v plakar-bench >/dev/null; then systemctl start --wait plakar-bench.service; \
	else echo 'plakar: run `make install` on a benchmark machine first'; fi

clean:
	rm -rf bin/
