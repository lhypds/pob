#!/bin/bash

# Rebuilds Pob, installs it, and brings back every instance that was running.
#
# The app that comes back is the installed one — Pob.app, with the grants it
# was given — rather than the build folder's binary, which borrows the
# terminal's: one command after a change, and what is on screen is the app as
# it is used. Signed with a certificate (see build.sh), the install keeps its
# Accessibility and Screen Recording grants from one build to the next.
#
# Usage: ./restart.sh [--debug] [instance…]
#   ./restart.sh             # the instances running now; none, and it asks
#   ./restart.sh pb-a703     # this one instead
#   ./restart.sh --debug     # a debug build for this Mac only — much quicker

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

DEBUG=0
NAMED=()
for arg in "$@"; do
    case "$arg" in
        --debug) DEBUG=1 ;;
        *) NAMED+=("$arg") ;;
    esac
done

# What is running, read off the cores: each was started with its instance.
RUNNING=()
while IFS= read -r instance; do
    [ -n "$instance" ] && RUNNING+=("$instance")
done < <(pgrep -fl 'pob-core .*--instance ' 2>/dev/null \
    | sed -n 's/.*--instance \([^ ]*\).*/\1/p' | sort -u)

INSTANCES=(${NAMED[@]+"${NAMED[@]}"})
if [ ${#INSTANCES[@]} -eq 0 ]; then
    INSTANCES=(${RUNNING[@]+"${RUNNING[@]}"})
fi

"$SCRIPT_DIR/stop.sh"

# install.sh will not replace an app that is still running, and a process told
# to quit takes a moment to.
for _ in $(seq 1 50); do
    pgrep -x Pob >/dev/null 2>&1 || pgrep -x pob-core >/dev/null 2>&1 || break
    sleep 0.1
done

if [ "$DEBUG" -eq 1 ]; then
    "$SCRIPT_DIR/build.sh" --debug
    "$ROOT_DIR/install.sh" --os macos --no-build
else
    "$ROOT_DIR/install.sh" --os macos
fi

# Where install.sh puts the app when it is told nothing else.
if [ -w "/Applications" ]; then
    POB="/Applications/Pob.app/Contents/Helpers/pob"
else
    POB="$HOME/Applications/Pob.app/Contents/Helpers/pob"
fi

echo ""
if [ ${#INSTANCES[@]} -eq 0 ]; then
    echo "▶️  Nothing was running — pick what to start."
    exec "$POB" launch
fi
echo "▶️  Launching ${INSTANCES[*]}…"
exec "$POB" launch "${INSTANCES[@]}"
