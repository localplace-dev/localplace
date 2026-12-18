#!/usr/bin/env bash
# Packages macOS binaries into localplace.app (a menu bar app: no Dock icon,
# no Terminal window) and zips it. Runs on macOS (needs lipo, sips, iconutil).
#
#   scripts/macapp.sh <version> <arm64 binary> <amd64 binary> <output.zip>
set -euo pipefail
VERSION="$1"; ARM="$2"; AMD="$3"; OUT="$4"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"; trap 'rm -rf "$WORK"' EXIT
APP="$WORK/localplace.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

lipo -create -output "$APP/Contents/MacOS/localplace" "$ARM" "$AMD"
chmod +x "$APP/Contents/MacOS/localplace"

ICONSET="$WORK/localplace.iconset"; mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do
  sips -z $s $s "$ROOT/assets/app-icon-1024.png" --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
  d=$((s * 2))
  sips -z $d $d "$ROOT/assets/app-icon-1024.png" --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/localplace.icns"

SHORT="${VERSION#v}"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>localplace</string>
  <key>CFBundleDisplayName</key><string>localplace</string>
  <key>CFBundleIdentifier</key><string>dev.localplace.app</string>
  <key>CFBundleExecutable</key><string>localplace</string>
  <key>CFBundleIconFile</key><string>localplace</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${SHORT}</string>
  <key>CFBundleVersion</key><string>${SHORT}</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

# privvy rides inside, so one download has both (PRIVVY_APP: a built privvy.app).
if [ -n "${PRIVVY_APP:-}" ] && [ -d "$PRIVVY_APP" ]; then
  ditto "$PRIVVY_APP" "$APP/Contents/Resources/privvy.app"
  echo "bundled privvy from $PRIVVY_APP"
fi

# Ad-hoc signature: not notarized, but keeps macOS from calling the app damaged.
codesign --force --deep --sign - "$APP" 2>/dev/null || true
rm -f "$OUT"
ditto -c -k --keepParent "$APP" "$OUT"
echo "built $OUT"
