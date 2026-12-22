#!/bin/bash

# Pob setup dispatcher. Detects which OS shell to use from the running kernel
# (Darwin → macos, Linux → linux-x11), records it in the SYSTEM file, then
# runs that shell's setup.sh. It only asks when the kernel is not one it
# knows, or when the detected OS has no shell folder here.
# The other root scripts (build/start/stop/restart) read SYSTEM and dispatch
# to the same folder.
#
# Usage:
#   ./setup.sh              # auto-detect from uname
#   ./setup.sh macos        # force a choice (overrides detection)
#   ./setup.sh linux-x11

set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SYSTEM_FILE="$SCRIPT_DIR/SYSTEM"

# Detect from the running kernel.
case "$(uname -s)" in
    Darwin) DETECTED="macos" ;;
    Linux)  DETECTED="linux-x11" ;;
    *)      DETECTED="" ;;
esac

normalize() {
    case "$1" in
        1|macos|macOS|mac) echo "macos" ;;
        2|linux|linux-x11|x11) echo "linux-x11" ;;
        *) echo "" ;;
    esac
}

# An explicit argument wins over detection.
SYSTEM="$(normalize "${1:-}")"
if [ -n "${1:-}" ] && [ -z "$SYSTEM" ]; then
    echo "❌ Unknown OS '$1'. Use: ./setup.sh [macos|linux-x11]"
    exit 1
fi

if [ -z "$SYSTEM" ] && [ -n "$DETECTED" ] && [ -f "$SCRIPT_DIR/$DETECTED/setup.sh" ]; then
    SYSTEM="$DETECTED"
    echo "Detected OS: $SYSTEM ($(uname -s))"
fi

# Nothing detected: ask.
if [ -z "$SYSTEM" ]; then
    echo "Could not detect your OS from uname ($(uname -s))."
    echo "Select your OS:"
    echo "  1) macOS        (macos)"
    echo "  2) Linux / X11  (linux-x11)"
    read -r -p "Choice: " ANSWER
    SYSTEM="$(normalize "$ANSWER")"
fi

if [ -z "$SYSTEM" ] || [ ! -f "$SCRIPT_DIR/$SYSTEM/setup.sh" ]; then
    echo "❌ Invalid choice. Use: ./setup.sh [macos|linux-x11]"
    exit 1
fi

echo "$SYSTEM" > "$SYSTEM_FILE"
echo "✅ SYSTEM set to: $SYSTEM"
echo ""

exec "$SCRIPT_DIR/$SYSTEM/setup.sh"
