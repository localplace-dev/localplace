#!/bin/sh
# localplace installer for macOS.
#
#   curl -fsSL https://localplace.dev/install.sh | sh
#
# Downloads the latest localplace.app, puts it in /Applications
# (or ~/Applications), and adds a `localplace` command. Read it first if you
# like: it only touches those two places. (Downloading the zip in a browser
# works too, but macOS then asks you to approve it in System Settings.)
set -eu

# One app for everyone: free until you sign in, then Pro.
URL="https://localplace-pro.localplace.workers.dev/app/localplace-macos.zip"

say() { printf '%s\n' "$*"; }
die() { printf 'localplace install: %s\n' "$*" >&2; exit 1; }

[ "$(uname -s)" = "Darwin" ] || die "this installer is for macOS. Other systems: https://localplace.dev/#install"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

say "Downloading localplace…"
curl -fsSL --retry 4 --retry-all-errors "$URL" -o "$tmp/localplace.zip" || die "download failed"
ditto -x -k "$tmp/localplace.zip" "$tmp" || die "could not unzip"
[ -d "$tmp/localplace.app" ] || die "localplace.app missing from the download"

if [ -w /Applications ]; then dest=/Applications; else dest="$HOME/Applications"; mkdir -p "$dest"; fi
rm -rf "$dest/localplace.app"
ditto "$tmp/localplace.app" "$dest/localplace.app"
# Downloaded with curl, so macOS never flagged it; clear the flag anyway in case.
xattr -dr com.apple.quarantine "$dest/localplace.app" 2>/dev/null || true

bin="$dest/localplace.app/Contents/MacOS/localplace"
if [ -w /usr/local/bin ] 2>/dev/null; then link=/usr/local/bin/localplace
else link="$HOME/.local/bin/localplace"; mkdir -p "$HOME/.local/bin"; fi
ln -sf "$bin" "$link"

say "Installed $("$bin" -version) to $dest/localplace.app"
say "Command: $link"
case ":$PATH:" in
  *":$(dirname "$link"):"*) ;;
  *) say "Add this to your shell profile so 'localplace' works everywhere:"
     say "  export PATH=\"$(dirname "$link"):\$PATH\"" ;;
esac
if pgrep -x localplace >/dev/null 2>&1; then
  say ""
  say "localplace is running: quit it from the @ in your menu bar and open it again to use the new version."
fi
say ""
say "Open it:  open -a localplace    (or: localplace 3000)"
say "Have Pro or Company? Click the @ in your menu bar and sign in, or run: localplace login"
