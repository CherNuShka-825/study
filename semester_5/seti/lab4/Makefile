GO ?= go
PROTOC ?= protoc
PROTO_PLUGIN_VERSION := v1.36.11
PROTO_DIR := internal/protocol/pb
BIN := bin/snake

.PHONY: all bootstrap generate build run clean
all: build
bootstrap:
	$(GO) install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTO_PLUGIN_VERSION)
	$(MAKE) generate
	$(GO) mod tidy
generate:
	PATH="$$PATH:$$($(GO) env GOPATH)/bin" $(PROTOC) --go_out=. --go_opt=paths=source_relative $(PROTO_DIR)/snakes.proto
build: generate
	mkdir -p bin
	$(GO) build -o $(BIN) ./cmd/snake
run: build
	./$(BIN)
clean:
	rm -rf bin
