#!/bin/bash

# Builds the Go core + macOS shell, then asks which instance(s) to start.
#
# Usage: ./launch.sh [instance…] [--fullscreen] [--start]
#   ./launch.sh                  # pick from the list; space ticks several
#   ./launch.sh pb-a703 pb-5b2c  # start these two side by side

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

echo "🔨 Building core (Go)..."
VERSION="$(cat "$ROOT_DIR/VERSION" 2>/dev/null || echo dev)"
(cd "$ROOT_DIR/core" && go build -o bin/pob-core ./cmd/pob-core && go build -ldflags="-X main.version=$VERSION" -o bin/pob ./cmd/pob)

echo "🔨 Building macOS shell (Swift)..."
(cd "$SCRIPT_DIR" && swift build)

# Then the freshly built CLI does the launching: it lists the instances and
# asks which to start (space ticks several), starts each with its own ports,
# and waits for every one to come up. Arguments go on to it — an instance
# name or several, --fullscreen, --start. It finds the build just made
# beside it in the checkout (see findApp in core/cmd/pob/launch.go).
cd "$ROOT_DIR"
exec "$ROOT_DIR/core/bin/pob" launch "$@"
