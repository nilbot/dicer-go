SHELL := /bin/bash
GO ?= go
BIN := bin
BINARIES := dicer-assigner dicer-demo-server dicer-demo-client

.PHONY: all build vet test tidy fmt clean run-assigner

all: build

build: $(addprefix $(BIN)/, $(BINARIES))

$(BIN)/dicer-assigner:    ; $(GO) build -o $@ ./cmd/dicer-assigner
$(BIN)/dicer-demo-server: ; $(GO) build -o $@ ./cmd/dicer-demo-server
$(BIN)/dicer-demo-client: ; $(GO) build -o $@ ./cmd/dicer-demo-client

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

tidy:
	$(GO) mod tidy

fmt:
	gofmt -s -w .

clean:
	rm -rf $(BIN)

run-assigner: $(BIN)/dicer-assigner
	./$(BIN)/dicer-assigner --target-config-dir=./examples/target_config
