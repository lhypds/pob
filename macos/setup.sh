#!/bin/bash

# Setup script for the Pob macOS shell.
# Configures the development environment: Go core + macOS Swift shell.

set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

echo "🚀 Setting up Pob (macOS) development environment..."

# Check for Swift
if ! command -v swift &> /dev/null; then
    echo "❌ Swift is not installed. Please install Xcode Command Line Tools:"
    echo "   xcode-select --install"
    exit 1
fi

SWIFT_VERSION_LINE="$(swift --version 2>&1 | grep -m1 'Swift version')"
echo "✅ Swift found: ${SWIFT_VERSION_LINE:-$(swift --version 2>&1 | head -1)}"

# The Swift the package needs is the manifest's tools version. An older Swift
# cannot read the manifest at all — and an older SwiftPM on a Command Line
# Tools-only install (Swift 5.8 on macOS 13, the newest the Intel-era stock
# tools reach) stops even before that, with xcrun unable to look up
# 'PlatformPath': the Command Line Tools have no Platforms folder, and SwiftPM
# only learnt to shrug at that in 5.9. Said here, in words, rather than left
# to the build to fail on.
REQUIRED_SWIFT="$(sed -n 's#^// swift-tools-version:[[:space:]]*\([0-9][0-9.]*\).*#\1#p' "$SCRIPT_DIR/Package.swift" | head -1)"
SWIFT_VERSION="$(echo "$SWIFT_VERSION_LINE" | sed -n 's/.*Swift version \([0-9][0-9.]*\).*/\1/p')"
version_lt() {
    # $1 < $2, comparing major.minor numerically
    local a_major="${1%%.*}" a_rest="${1#*.}" b_major="${2%%.*}" b_rest="${2#*.}"
    local a_minor="${a_rest%%.*}" b_minor="${b_rest%%.*}"
    [ "$a_rest" = "$1" ] && a_minor=0
    [ "$b_rest" = "$2" ] && b_minor=0
    [ "$a_major" -lt "$b_major" ] || { [ "$a_major" -eq "$b_major" ] && [ "$a_minor" -lt "$b_minor" ]; }
}
if [ -n "$REQUIRED_SWIFT" ] && [ -n "$SWIFT_VERSION" ] && version_lt "$SWIFT_VERSION" "$REQUIRED_SWIFT"; then
    MACOS_VERSION="$(sw_vers -productVersion 2>/dev/null || echo '?')"
    echo "❌ Swift $SWIFT_VERSION is too old: macos/Package.swift needs Swift $REQUIRED_SWIFT or newer."
    echo "   This macOS is $MACOS_VERSION, with the toolchain at: $(xcode-select -p 2>/dev/null || echo '?')"
    echo ""
    echo "   Swift $REQUIRED_SWIFT ships with Xcode 15 and its Command Line Tools, which need"
    echo "   macOS 13.5 or later (the same on Intel and Apple Silicon):"
    echo "     - macOS 13.5 – 13.x: install \"Command Line Tools for Xcode 15.2\" — from"
    echo "       https://developer.apple.com/download/all/ or, when it is offered:"
    echo "         softwareupdate --list"
    echo "         softwareupdate --install \"Command Line Tools for Xcode-15.2\""
    echo "       or install Xcode 15.2 itself and point the tools at it:"
    echo "         sudo xcode-select -s /Applications/Xcode.app/Contents/Developer"
    echo "     - macOS 14 or later: xcode-select --install gives a current Swift."
    echo "     - macOS 13.0 – 13.4: the newest tools are Xcode 14.3.1 (Swift 5.8) — update"
    echo "       macOS first (Software Update; every Mac on 13 can take 13.5)."
    echo "   Then run ./setup.sh again."
    exit 1
fi

# Only the Command Line Tools, no Xcode: xcrun cannot name a platform path.
# On Swift 5.9 and later SwiftPM takes that as a warning ("could not determine
# XCTest paths") and builds anyway — it is only tests that would need it.
if ! xcrun --sdk macosx --show-sdk-platform-path >/dev/null 2>&1; then
    echo "ℹ️  Command Line Tools only (no Xcode.app selected): the Swift build will warn"
    echo "   \"could not determine XCTest paths\" and go on; the warning is harmless."
    echo "   Should it stop there instead, install Xcode and select it:"
    echo "     sudo xcode-select -s /Applications/Xcode.app/Contents/Developer"
fi

# Check for Go
if ! command -v go &> /dev/null; then
    echo "❌ Go is not installed. Install it with Homebrew or MacPorts:"
    echo "   brew install go          # or: sudo port install go"
    echo "   (or download from https://go.dev/dl/)"
    exit 1
fi

echo "✅ Go found: $(go version)"

# Verify project layout
if [ ! -f "$ROOT_DIR/core/go.mod" ]; then
    echo "❌ core/go.mod not found — is this the project root?"
    exit 1
fi

if [ ! -f "$SCRIPT_DIR/Package.swift" ]; then
    echo "❌ macos/Package.swift not found — is this the project root?"
    exit 1
fi

# Initialize settings.json from example when available
if [ ! -f "$ROOT_DIR/settings.json" ] && [ -f "$ROOT_DIR/settings.json.example" ]; then
    cp "$ROOT_DIR/settings.json.example" "$ROOT_DIR/settings.json"
    echo "✅ Created settings.json from settings.json.example"
fi

# Download Go module dependencies (currently none — stdlib only) and build
echo "🔨 Building core (Go)..."
VERSION="$(cat "$ROOT_DIR/VERSION" 2>/dev/null || echo dev)"
(cd "$ROOT_DIR/core" && go mod download && go build -o bin/pob-core ./cmd/pob-core && go build -ldflags="-X main.version=$VERSION" -o bin/pob ./cmd/pob)
echo "✅ core build successful"

echo "🔨 Building macOS shell (Swift)..."
(cd "$SCRIPT_DIR" && swift build)
echo "✅ macOS shell build successful"

echo ""
echo "Done. Start the app with ./launch.sh (asks which instance) or ./restart.sh (background)."
