#!/bin/sh
# privvy installer for macOS.
#
#   curl -fsSL https://localplace.dev/privvy/install.sh | sh
#
# Downloads the latest privvy.app from GitHub, puts it in /Applications
# (or ~/Applications), and adds a `privvy` command. Read it first if you like:
# it only touches those two places.
set -eu

REPO="localplace-dev/privvy"
URL="https://github.com/$REPO/releases/latest/download/privvy-macos.zip"

say() { printf '%s\n' "$*"; }
die() { printf 'privvy install: %s\n' "$*" >&2; exit 1; }

[ "$(uname -s)" = "Darwin" ] || die "this installer is for macOS. On Windows run: irm https://localplace.dev/privvy/install-windows.txt | iex"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

say "Downloading privvy…"
curl -fsSL --retry 4 --retry-all-errors "$URL" -o "$tmp/privvy.zip" || die "download failed"
ditto -x -k "$tmp/privvy.zip" "$tmp" || die "could not unzip"
[ -d "$tmp/privvy.app" ] || die "privvy.app missing from the download"

if [ -w /Applications ]; then dest=/Applications; else dest="$HOME/Applications"; mkdir -p "$dest"; fi
rm -rf "$dest/privvy.app"
ditto "$tmp/privvy.app" "$dest/privvy.app"
# Downloaded with curl, so macOS never flagged it; clear the flag anyway in case.
xattr -dr com.apple.quarantine "$dest/privvy.app" 2>/dev/null || true

bin="$dest/privvy.app/Contents/MacOS/privvy"
if [ -w /usr/local/bin ] 2>/dev/null; then link=/usr/local/bin/privvy
else link="$HOME/.local/bin/privvy"; mkdir -p "$HOME/.local/bin"; fi
ln -sf "$bin" "$link"

say "Installed privvy to $dest/privvy.app"
say "Command: $link"
case ":$PATH:" in
  *":$(dirname "$link"):"*) ;;
  *) say "Add this to your shell profile so 'privvy' works everywhere:"
     say "  export PATH=\"$(dirname "$link"):\$PATH\"" ;;
esac
say ""
say "Try it:  privvy example.com"
