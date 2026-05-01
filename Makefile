.PHONY: build test test-all fmt vet clean help

BIN := site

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

help:
	@echo "Targets:"
	@echo "  build    -- compile to ./$(BIN)"
	@echo "  test     -- unit tests with coverage"
	@echo "  test-all -- unit + integration tests"
	@echo "  fmt      -- gofumpt + goimports"
	@echo "  vet      -- go vet"
	@echo "  clean    -- remove built binary"
