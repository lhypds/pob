#!/bin/bash

# Dispatches to the OS shell recorded in the SYSTEM file (see ./setup.sh).

set -euo pipefail

# Braces, so bash has read the whole script before the pull below can rewrite
# it underneath itself.
{
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SYSTEM_FILE="$SCRIPT_DIR/SYSTEM"

if [ ! -f "$SYSTEM_FILE" ]; then
    echo "❌ No SYSTEM file found — run ./setup.sh first."
    exit 1
fi

SYSTEM="$(tr -d '[:space:]' < "$SYSTEM_FILE")"

# Pull first, so a restart builds what is on the remote now. A pull that cannot
# go through (offline, diverged, a local edit in the way) is said and stepped
# over: a restart is still wanted on a machine with no network.
if git -C "$SCRIPT_DIR" rev-parse --is-inside-work-tree &> /dev/null; then
    echo "⬇️  Pulling latest..."
    git -C "$SCRIPT_DIR" pull --ff-only || echo "⚠️  git pull failed — restarting with the code already here."
fi

if [ ! -f "$SCRIPT_DIR/$SYSTEM/restart.sh" ]; then
    echo "❌ Unknown SYSTEM '$SYSTEM' — run ./setup.sh again."
    exit 1
fi

exec "$SCRIPT_DIR/$SYSTEM/restart.sh" "$@"
}
