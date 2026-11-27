BIN_DIR := bin
GO := go
WAILS ?= $(shell go env GOPATH)/bin/wails

.PHONY: all build build-node build-wallet build-miner build-gui test race vet fmt vuln clean run-node

all: build

build: build-node build-wallet build-miner

build-node:
	$(GO) build -o $(BIN_DIR)/pixelpay-node ./cmd/node

build-wallet:
	$(GO) build -o $(BIN_DIR)/pixelpay-wallet ./cmd/wallet

build-miner:
	$(GO) build -o $(BIN_DIR)/pixelpay-miner ./cmd/miner

build-gui:
	cd cmd/wallet-gui && $(WAILS) build -s -clean -o pixelpay-wallet-gui
	@echo "GUI built in cmd/wallet-gui/build/bin"

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...

clean:
	rm -rf $(BIN_DIR)

run-node: build-node
	./$(BIN_DIR)/pixelpay-node
