.PHONY: build test test-all fmt vet clean dev-nats help

BIN := site
DEV_NATS_PORT ?= 4222
DEV_NATS_DIR ?= $(TMPDIR)nats-portal-dev

build:
	go build -o $(BIN) ./

test:
	go test -cover ./...

test-all:
	go test -cover ./...
	go test -tags=integration -cover ./...

fmt:
	gofumpt -w .
	goimports -w .

vet:
	go vet ./...

clean:
	rm -f $(BIN)

# Run a real nats-server -js for interactive testing. Requires nats-server
# in $$PATH. JetStream store goes under $$TMPDIR so it doesn't pollute the
# home directory; Ctrl-C cleans up.
dev-nats:
	@command -v nats-server >/dev/null || { echo "nats-server not in PATH; brew install nats-server or grab a release"; exit 1; }
	@mkdir -p "$(DEV_NATS_DIR)"
	@echo "store: $(DEV_NATS_DIR)  port: $(DEV_NATS_PORT)"
	@echo "use:    ./$(BIN) -server nats://127.0.0.1:$(DEV_NATS_PORT)"
	nats-server -js -sd "$(DEV_NATS_DIR)" -a 127.0.0.1 -p $(DEV_NATS_PORT)

help:
	@echo "Targets:"
	@echo "  build     -- compile to ./$(BIN)"
	@echo "  test      -- unit tests with coverage"
	@echo "  test-all  -- unit + integration tests (build-tagged)"
	@echo "  dev-nats  -- run a local nats-server -js for interactive use"
	@echo "  fmt       -- gofumpt + goimports"
	@echo "  vet       -- go vet"
	@echo "  clean     -- remove built binary"
