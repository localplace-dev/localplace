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
# Make 'localplace' work in new terminals: add its folder to the shell's
# PATH, once, in the profile that shell reads at start.
dir=$(dirname "$link")
case ":$PATH:" in
  *":$dir:"*) ;;
  *) case "$(basename "${SHELL:-zsh}")" in
       bash) profile="$HOME/.bash_profile" ;;
       zsh) profile="$HOME/.zshrc" ;;
       *) profile="" ;;
     esac
     line="export PATH=\"$dir:\$PATH\"  # added by localplace"
     if [ -n "$profile" ] && ! grep -qs "added by localplace" "$profile"; then
       printf '\n%s\n' "$line" >> "$profile"
       say "Added $dir to your PATH in $profile. Open a new terminal window, or run: source $profile"
     elif [ -z "$profile" ]; then
       say "Add this to your shell profile so 'localplace' works everywhere:"
       say "  $line"
     fi ;;
esac
# A running localplace app is the old version: restart it on the new one.
# Only the app (its PID is in command-center.json), never an AI agent's
# `localplace mcp`: those pick up the new version when their session restarts.
info="$HOME/Library/Application Support/localplace/command-center.json"
pid=$(sed -n 's/.*"pid":\([0-9]*\).*/\1/p' "$info" 2>/dev/null || true)
if [ -n "$pid" ] && ps -p "$pid" -o comm= 2>/dev/null | grep -q localplace; then
  kill "$pid" 2>/dev/null || true
  i=0; while ps -p "$pid" >/dev/null 2>&1 && [ $i -lt 20 ]; do sleep 0.25; i=$((i+1)); done
  open -a "$dest/localplace.app" --args app
  say ""
  say "Restarted localplace on the new version. Apps you left on for your phone come back on by themselves."
else
  open -a "$dest/localplace.app" --args app 2>/dev/null || true
fi
if pgrep -f "localplace mcp" >/dev/null 2>&1; then
  say "AI agents using localplace right now: restart their sessions to get the new version's tools."
fi
say ""
say "Open it any time:  open -a localplace    (or: localplace 3000)"
say "Have Pro or Company? Click the @ in your menu bar and sign in, or run: localplace login"
