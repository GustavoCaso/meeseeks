.PHONY: build test test-race lint generate-test-coverage clean install help gui-test gui-build gui-install gui-uninstall

.DEFAULT_GOAL := help

GUI_APP := gui/dist/Meeseeks.app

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

gui-build:
	rm -rf $(GUI_APP)
	mkdir -p $(GUI_APP)/Contents/MacOS
	cp gui/packaging/Info.plist $(GUI_APP)/Contents/Info.plist
	mkdir -p $(GUI_APP)/Contents/Resources
	cp gui/packaging/Meeseeks.icns $(GUI_APP)/Contents/Resources/Meeseeks.icns
	cd gui && MACOSX_DEPLOYMENT_TARGET=11.0 go build -tags production -trimpath -ldflags "-s -w" -o dist/Meeseeks.app/Contents/MacOS/Meeseeks .
	codesign --force --deep --sign - $(GUI_APP)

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
	@echo "  gui-build              - Build the macOS desktop app"
	@echo "  gui-install            - Install the desktop app to ~/Applications"
	@echo "  gui-uninstall          - Quit and remove the desktop app from ~/Applications"
	@echo "  clean                  - Clean build artifacts"
	@echo "  help                   - Show this help message"
