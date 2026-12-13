#!/bin/bash
# Builds Pob.app bundle: Go core (pob-core) + Swift shell, assembled together.
# Produces: ./macos/macos_app/Pob.app  (ad-hoc signed, no sandbox)
#
# A release build is universal — every binary in the bundle carries both an
# Apple Silicon and an Intel slice — so the one zip runs on either Mac. A debug
# build is for the machine it was made on and carries that one alone.
#
# Usage:
#   ./build.sh              # release build (universal: arm64 + x86_64)
#   ./build.sh --debug      # debug build (this Mac's architecture only)

set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# ── options ─────────────────────────────────────────────────────────────────
CONFIG="release"
SWIFT_FLAGS=(-c release --arch arm64 --arch x86_64)
GO_ARCHS="arm64 amd64"
for arg in "$@"; do
  [[ "$arg" == "--debug" ]] && { CONFIG="debug"; SWIFT_FLAGS=(-c debug); GO_ARCHS="$(go env GOARCH)"; }
done

VERSION="$(cat "$ROOT_DIR/VERSION" 2>/dev/null || echo '0.0.1')"
APP_NAME="Pob"
BUNDLE_ID="com.gcc3.pob"
MACOS_DIR="$SCRIPT_DIR"
OUTPUT_DIR="$MACOS_DIR/macos_app"
APP_BUNDLE="$OUTPUT_DIR/$APP_NAME.app"
CONTENTS="$APP_BUNDLE/Contents"
# Not core/bin/pob-core and core/bin/pob: those are what the dev scripts
# (launch.sh, restart.sh) build, and `go build -o` refuses to overwrite a
# universal binary — it does not recognise one as its own output.
CORE_BINARY="$ROOT_DIR/core/bin/pob-core-universal"
CLI_BINARY="$ROOT_DIR/core/bin/pob-universal"

# ── clean old zips and dmgs ─────────────────────────────────────────────────
# The macOS zip and dmg are made by release.sh, but a build here is still a build:
# a zip of another version is stale the moment this one starts, and release.sh
# globs Pob-*.zip / Pob-*.dmg — one left behind looks like an asset of this release.
for OLD in "$ROOT_DIR"/Pob-*.zip "$ROOT_DIR"/Pob-*.dmg; do
    [[ -e "$OLD" ]] || continue
    OLD_VERSION="${OLD##*/}"; OLD_VERSION="${OLD_VERSION%.*}"; OLD_VERSION="${OLD_VERSION#Pob-}"
    if [[ "${OLD_VERSION%%-*}" != "$VERSION" ]]; then
        echo "Removing old release file: ${OLD##*/}"
        rm -f "$OLD"
    fi
done

# ── build core (Go) ──────────────────────────────────────────────────────────
# One build per architecture, joined into a single file: Go builds for one
# target at a time and has no notion of a universal binary, but lipo does.
echo "Building pob-core and pob CLI (Go: $GO_ARCHS)…"
CORE_SLICES=()
CLI_SLICES=()
for GO_ARCH in $GO_ARCHS; do
  (cd "$ROOT_DIR/core" \
    && GOOS=darwin GOARCH="$GO_ARCH" go build -trimpath -ldflags="-s -w" \
         -o "bin/pob-core-$GO_ARCH" ./cmd/pob-core \
    && GOOS=darwin GOARCH="$GO_ARCH" go build -trimpath -ldflags="-s -w -X main.version=$VERSION" \
         -o "bin/pob-$GO_ARCH" ./cmd/pob)
  CORE_SLICES+=("$ROOT_DIR/core/bin/pob-core-$GO_ARCH")
  CLI_SLICES+=("$ROOT_DIR/core/bin/pob-$GO_ARCH")
done
lipo -create "${CORE_SLICES[@]}" -output "$CORE_BINARY"
lipo -create "${CLI_SLICES[@]}" -output "$CLI_BINARY"
rm -f "${CORE_SLICES[@]}" "${CLI_SLICES[@]}"

# ── build shell (Swift) ──────────────────────────────────────────────────────
echo "Building macOS shell ($CONFIG)…"
(cd "$MACOS_DIR" && swift build "${SWIFT_FLAGS[@]}")
# Asked for rather than assumed: where the product lands depends on the
# toolchain and on how many architectures were asked for.
BINARY_SRC="$(cd "$MACOS_DIR" && swift build "${SWIFT_FLAGS[@]}" --show-bin-path)/$APP_NAME"

# ── assemble bundle ──────────────────────────────────────────────────────────
echo "Assembling $APP_NAME.app…"
rm -rf "$APP_BUNDLE"
mkdir -p "$CONTENTS/MacOS"

cp "$BINARY_SRC" "$CONTENTS/MacOS/$APP_NAME"
cp "$CORE_BINARY" "$CONTENTS/MacOS/pob-core"
# The CLI goes to Helpers/, not MacOS/: the filesystem is case-insensitive,
# so MacOS/pob would overwrite the Pob app executable.
mkdir -p "$CONTENTS/Helpers"
cp "$CLI_BINARY" "$CONTENTS/Helpers/pob"

# ── vm/msb ───────────────────────────────────────────────────────────────────
# What `pob launch --msb` runs: the microVM's image, its workload, and the
# script that starts it. Named one by one rather than copied as a directory, so
# a local .build/ stamp never travels into a signed bundle.
mkdir -p "$CONTENTS/Resources/vm/msb"
for MSB_FILE in launch.sh run.sh Dockerfile README.md; do
  cp "$ROOT_DIR/vm/msb/$MSB_FILE" "$CONTENTS/Resources/vm/msb/$MSB_FILE"
done
chmod 755 "$CONTENTS/Resources/vm/msb/launch.sh" "$CONTENTS/Resources/vm/msb/run.sh"

# ── app icon ─────────────────────────────────────────────────────────────────
echo "Generating app icon…"
mkdir -p "$CONTENTS/Resources"
ICONSET_DIR="$MACOS_DIR/.build/Pob.iconset"
ICNS_PATH="$CONTENTS/Resources/AppIcon.icns"
mkdir -p "$ICONSET_DIR"

# The master the Windows .ico and the Linux .png are cut from too, so all three
# platforms show the same icon. assets/icon/generate_icon.swift redraws it.
BASE_PNG="$ROOT_DIR/assets/icon/pob_icon_1024.png"
if [ ! -f "$BASE_PNG" ]; then
  echo "❌ Missing $BASE_PNG — regenerate it with: swift assets/icon/generate_icon.swift"
  exit 1
fi

# Resize to all required iconset sizes
for SIZE in 16 32 128 256 512; do
  sips -z $SIZE $SIZE "$BASE_PNG" --out "$ICONSET_DIR/icon_${SIZE}x${SIZE}.png" > /dev/null
  DOUBLE=$((SIZE * 2))
  sips -z $DOUBLE $DOUBLE "$BASE_PNG" --out "$ICONSET_DIR/icon_${SIZE}x${SIZE}@2x.png" > /dev/null
done

iconutil -c icns "$ICONSET_DIR" -o "$ICNS_PATH"
rm -rf "$ICONSET_DIR"

# ── Info.plist ───────────────────────────────────────────────────────────────
cat > "$CONTENTS/Info.plist" << PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>             <string>$APP_NAME</string>
  <key>CFBundleDisplayName</key>      <string>$APP_NAME</string>
  <key>CFBundleIdentifier</key>       <string>$BUNDLE_ID</string>
  <key>CFBundleVersion</key>          <string>$VERSION</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleExecutable</key>       <string>$APP_NAME</string>
  <key>CFBundlePackageType</key>      <string>APPL</string>
  <key>CFBundleIconFile</key>         <string>AppIcon</string>
  <key>CFBundleSignature</key>        <string>????</string>
  <key>LSMinimumSystemVersion</key>   <string>12.0</string>
  <key>NSHighResolutionCapable</key>  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key><true/>

  <!-- Privacy usage descriptions shown in System Settings prompts -->
  <key>NSAccessibilityUsageDescription</key>
  <string>Pob needs Accessibility access to control the mouse and keyboard on your behalf.</string>

  <key>NSScreenCaptureUsageDescription</key>
  <string>Pob needs Screen Recording access to capture the screen for AI analysis.</string>

  <key>NSLocalNetworkUsageDescription</key>
  <string>Pob serves its remote control page to your phone or another computer on this network.</string>

  <key>NSCameraUsageDescription</key>
  <string>Pob reads a camera pointed at another computer's screen when IO is set to Hardware.</string>
</dict>
</plist>
PLIST

# ── entitlements (no sandbox — CGEvent/AXUIElement require it disabled) ──────
ENTITLEMENTS="$OUTPUT_DIR/Pob.entitlements"
mkdir -p "$OUTPUT_DIR"
cat > "$ENTITLEMENTS" << ENT
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>com.apple.security.app-sandbox</key>        <false/>
  <key>com.apple.security.network.server</key>     <true/>
  <key>com.apple.security.network.client</key>     <true/>
  <key>com.apple.security.device.camera</key>      <true/>
</dict>
</plist>
ENT

# ── code sign ────────────────────────────────────────────────────────────────
# A Developer ID when there is one. Without it, a build for this machine takes
# an Apple Development certificate before it settles for ad-hoc (-): macOS
# keeps an Accessibility or Screen Recording grant against the signature, and
# an ad-hoc signature is the binary's own hash — new with every build, so every
# install means granting both again. Signed with a certificate, the grant is
# kept against the certificate and the bundle ID, and the next build still has
# it. A release (POB_RELEASE=1, set by release.sh) never takes that
# certificate: it is for this developer's machines, not for anyone else's.
# POB_SIGN_IDENTITY names one outright.
VALID_IDENTITIES=$(security find-identity -v -p codesigning 2>/dev/null | grep -v CSSMERR || true)
IDENTITY="${POB_SIGN_IDENTITY:-}"
IDENTITY_NAME=""
if [[ -z "$IDENTITY" ]]; then
  IDENTITY=$(echo "$VALID_IDENTITIES" \
    | grep -o '"Developer ID Application:[^"]*"' | head -1 | tr -d '"' || true)
fi
if [[ -z "$IDENTITY" && "${POB_RELEASE:-0}" != "1" ]]; then
  # By hash: two certificates can carry one name, a revoked one among them.
  LINE=$(echo "$VALID_IDENTITIES" | grep '"Apple Development:' | head -1 || true)
  if [[ -n "$LINE" ]]; then
    IDENTITY=$(echo "$LINE" | awk '{print $2}')
    IDENTITY_NAME=$(echo "$LINE" | grep -o '"[^"]*"' | tr -d '"')
  fi
fi

if [[ -z "$IDENTITY" ]]; then
  echo "No signing certificate found — using ad-hoc signature."
  IDENTITY="-"
fi

echo "Signing with: ${IDENTITY_NAME:-$IDENTITY}"
# Sign the embedded Go binaries first, then the bundle.
codesign --force --options runtime \
  --entitlements "$ENTITLEMENTS" \
  --sign "$IDENTITY" \
  "$CONTENTS/MacOS/pob-core"
codesign --force --options runtime \
  --entitlements "$ENTITLEMENTS" \
  --sign "$IDENTITY" \
  "$CONTENTS/Helpers/pob"
codesign --force --deep --options runtime \
  --entitlements "$ENTITLEMENTS" \
  --sign "$IDENTITY" \
  "$APP_BUNDLE"

# ── assemble dist ────────────────────────────────────────────────────────────
# What release.sh zips: the app with the guide beside it, the same folder shape
# the Linux and Windows releases unzip to. A .app on its own has nowhere to put
# a README a person can read before installing anything.
DIST_DIR="$OUTPUT_DIR/dist/Pob"
echo "Assembling dist/Pob…"
rm -rf "$OUTPUT_DIR/dist"
mkdir -p "$DIST_DIR"
ditto "$APP_BUNDLE" "$DIST_DIR/Pob.app"
cp "$MACOS_DIR/README.txt" "$DIST_DIR/README.txt"
# The license travels with the binary: it permits redistribution only when the
# terms come along with it.
cp "$ROOT_DIR/LICENSE" "$DIST_DIR/LICENSE"
cp "$ROOT_DIR/VERSION" "$DIST_DIR/VERSION" 2>/dev/null || true

echo ""
echo "Done: $APP_BUNDLE"
echo "  Version : $VERSION"
echo "  Config  : $CONFIG"
echo "  Archs   : $(lipo -archs "$CONTENTS/MacOS/$APP_NAME")"
echo "  Signed  : $IDENTITY"
echo "  Dist    : $DIST_DIR"
echo ""
echo "Run with:  open \"$APP_BUNDLE\""
