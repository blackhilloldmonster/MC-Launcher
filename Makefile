SHELL := /bin/bash

GO ?= go
export GOTOOLCHAIN := go1.26.10

APP_NAME := MC-Launcher
BIN := bin/$(APP_NAME)
WAILS ?= $(shell command -v wails3 2>/dev/null || echo $(CURDIR)/.tools/bin/wails3)
WAILS_DIR := $(dir $(WAILS))
WAILS_PATH := $(WAILS_DIR):$(PATH)

.PHONY: test fmt vet probe dev build-amd64 build-arm64 package-amd64 package-arm64 package-both verify-toolchain verify-minos verify-minos-arm64

test:
	$(GO) test ./...

fmt:
	gofmt -w cmd internal

vet:
	$(GO) vet ./...

probe:
	$(GO) run ./cmd/mcl-probe -version 1.16.5 -list

dev:
	PATH="$(WAILS_PATH)" $(WAILS) dev

build-amd64:
	PATH="$(WAILS_PATH)" $(WAILS) build GOOS=darwin GOARCH=amd64
	$(MAKE) verify-minos

build-arm64:
	PATH="$(WAILS_PATH)" $(WAILS) build GOOS=darwin GOARCH=arm64
	$(MAKE) verify-minos-arm64

package-amd64:
	PATH="$(WAILS_PATH)" $(WAILS) package GOOS=darwin GOARCH=amd64
	$(MAKE) verify-minos

package-arm64:
	PATH="$(WAILS_PATH)" $(WAILS) package GOOS=darwin GOARCH=arm64
	$(MAKE) verify-minos-arm64

verify-toolchain:
	@$(GO) version | grep -q 'go1.26.10' || (echo "expected Go 1.26.10, got: $$($(GO) version)"; exit 1)

verify-minos: verify-toolchain
	@test -f "$(BIN)" || (echo "missing $(BIN); run make build-amd64 first"; exit 1)
	@vtool -show-build "$(BIN)" | grep -q 'minos 12.0' || (echo "minos is not 12.0"; exit 1)
	@file "$(BIN)" | grep -q 'x86_64' || (echo "$(BIN) is not x86_64"; exit 1)
	@echo "verified: $(BIN) is x86_64 with minos 12.0"

verify-minos-arm64: verify-toolchain
	@test -f "$(BIN)" || (echo "missing $(BIN); run make build-arm64 first"; exit 1)
	@vtool -show-build "$(BIN)" | grep -q 'minos 12.0' || (echo "minos is not 12.0"; exit 1)
	@file "$(BIN)" | grep -q 'arm64' || (echo "$(BIN) is not arm64"; exit 1)
	@echo "verified: $(BIN) is arm64 with minos 12.0"

package-both:
	rm -rf bin/MC-Launcher-arm64.app bin/MC-Launcher-amd64.app
	$(MAKE) package-arm64
	rm -rf bin/package-arm64
	mkdir -p bin/package-arm64
	cp -R bin/MC-Launcher.app bin/package-arm64/MC-Launcher.app
	rm -f bin/package-arm64/MC-Launcher.app/Contents/Resources/Assets.car
	codesign --force --deep --sign - bin/package-arm64/MC-Launcher.app
	$(MAKE) package-amd64
	rm -rf bin/package-amd64
	mkdir -p bin/package-amd64
	cp -R bin/MC-Launcher.app bin/package-amd64/MC-Launcher.app
	rm -f bin/package-amd64/MC-Launcher.app/Contents/Resources/Assets.car
	codesign --force --deep --sign - bin/package-amd64/MC-Launcher.app
