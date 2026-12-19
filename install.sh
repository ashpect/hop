#!/bin/sh
# Installs Hop for Mac: downloads the newest Hop, puts it in Applications and
# opens it. Run it again to update. It replaces a Hop that is already there.
#
#   curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh
#
# Gatekeeper asks "Open Anyway" only for a file that an app such as a browser
# marked as downloaded. A download made here in the terminal is not marked, so
# Hop opens at once. macOS still scans it for known malware.
# HOP_INSTALL_DIR puts it somewhere other than Applications.
set -eu

# Everything runs from the last line, so a script cut off on its way does nothing.
main() {
  url=https://github.com/ashpect/hop/releases/latest/download/Hop.dmg

  if [ "$(uname)" != Darwin ]; then
    echo "Hop is a Mac app. On another computer, use the website: https://hop.ashpect.me" >&2
    exit 1
  fi
  if [ "$(sw_vers -productVersion | cut -d. -f1)" -lt 14 ]; then
    echo "Hop needs macOS 14 or newer. This Mac has $(sw_vers -productVersion)." >&2
    exit 1
  fi
  if [ "$(id -u)" = 0 ]; then
    echo "Run this as yourself, without sudo: Hop belongs to your own account." >&2
    exit 1
  fi
  if pgrep -x Hop >/dev/null; then
    echo "Hop is running. Quit it (the Hop menu, Quit Hop), then run this again." >&2
    exit 1
  fi

  dir=${HOP_INSTALL_DIR:-/Applications}
  if [ -z "${HOP_INSTALL_DIR:-}" ] && [ ! -w /Applications ]; then
    dir=$HOME/Applications # an account that is not an admin has its own
    mkdir -p "$dir"
  fi
  if [ ! -d "$dir" ] || [ ! -w "$dir" ]; then
    echo "This account cannot put an app in $dir." >&2
    exit 1
  fi
  dir=$(cd "$dir" && pwd)

  tmp=$(mktemp -d)
  trap 'hdiutil detach -quiet "$tmp/mnt" 2>/dev/null || true; rm -rf "$tmp" "$dir/.Hop.app.new"' EXIT

  echo "Downloading Hop..."
  curl -fsSL --retry 3 -o "$tmp/Hop.dmg" "$url"
  mkdir "$tmp/mnt"
  hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/mnt" "$tmp/Hop.dmg"

  # The new copy is whole before the old one moves away.
  rm -rf "$dir/.Hop.app.new" "$dir/.Hop.app.old"
  cp -R "$tmp/mnt/Hop.app" "$dir/.Hop.app.new"
  codesign --verify --deep --strict "$dir/.Hop.app.new"
  if [ -e "$dir/Hop.app" ] && ! mv "$dir/Hop.app" "$dir/.Hop.app.old"; then
    echo "macOS did not let this terminal replace the Hop in $dir. Drag that Hop to the Trash, then run this again." >&2
    exit 1
  fi
  mv "$dir/.Hop.app.new" "$dir/Hop.app"
  rm -rf "$dir/.Hop.app.old" || true

  echo "Hop $(defaults read "$dir/Hop.app/Contents/Info" CFBundleShortVersionString) is in $dir."
  open "$dir/Hop.app"
}

main "$@"
