.PHONY: build test test-race lint generate-test-coverage clean install help gui-test gui-build gui-install gui-uninstall gui-wails3 gui-bindings

.DEFAULT_GOAL := help

GUI_APP := gui/dist/Meeseeks.app
GUI_TOOLS := $(CURDIR)/gui/.bin
WAILS3 := $(GUI_TOOLS)/wails3
# wails3 CLI version pinned to the Wails module version in gui/go.mod.
WAILS_VERSION = $(shell cd gui && go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)
# Version stamped into Meeseeks.app (e.g. 0.3.0). Empty keeps packaging/Info.plist's.
GUI_VERSION ?=

build:
	go build -o meeseeks ./cmd/meeseeks

test:
	go test ./...
	
test-race:
	go test ./... -race

lint:
	golangci-lint run --fix
	
format:
	golangci-lint fmt .
	
install:
	go install ./cmd/meeseeks/.

generate-test-coverage:
	@echo "Generating coverage report"
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	open coverage.html
	
gui-test:
	cd gui && go test ./...
	node --test gui/jstest/*.test.mjs

gui-wails3:
	GOBIN="$(GUI_TOOLS)" go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION)

# Regenerates gui/frontend/bindings from the Go services. Commit the result.
gui-bindings: gui-wails3
	cd gui && PATH="$(GUI_TOOLS):$$PATH" "$(WAILS3)" task bindings

# CI and the release workflow run this same target.
gui-build: gui-wails3
	cd gui && PATH="$(GUI_TOOLS):$$PATH" "$(WAILS3)" package VERSION="$(GUI_VERSION)"

gui-install: gui-build
	mkdir -p "$(HOME)/Applications"
	rm -rf "$(HOME)/Applications/Meeseeks.app"
	cp -R $(GUI_APP) "$(HOME)/Applications/Meeseeks.app"

gui-uninstall:
	@pkill -f "$(HOME)/Applications/Meeseeks.app/Contents/MacOS/[M]eeseeks" || true
	rm -rf "$(HOME)/Applications/Meeseeks.app"

clean:
	rm -f meeseeks coverage.out coverage.html
	rm -rf gui/dist

help:
	@echo "Available targets:"
	@echo "  build                  - Build the CLI binary"
	@echo "  test                   - Run all tests"
	@echo "  test-race              - Run all tests with the race detector"
	@echo "  generate-test-coverage - Generate coverage report"
	@echo "  lint                   - Run golangci-lint"
	@echo "  gui-test               - Run desktop app tests (Go and JS; JS needs node)"
	@echo "  gui-wails3             - Install the wails3 CLI pinned to gui/go.mod into gui/.bin"
	@echo "  gui-bindings           - Regenerate the desktop app's JS bindings (gui/frontend/bindings); commit the result"
	@echo "  gui-build              - Build universal gui/dist/Meeseeks.app with wails3 (GUI_VERSION=x.y.z to stamp a version)"
	@echo "  gui-install            - Install the desktop app to ~/Applications"
	@echo "  gui-uninstall          - Quit and remove the desktop app from ~/Applications"
	@echo "  clean                  - Clean build artifacts"
	@echo "  help                   - Show this help message"
