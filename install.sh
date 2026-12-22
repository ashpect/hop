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
# A Hop signed by an Apple developer is replaced only by one that the same developer signed,
# and never by an older one.
set -eu

# quit_first: stops here while Hop runs.
quit_first() {
  if pgrep -x Hop >/dev/null; then
    echo "Hop is running. Quit it (the Hop menu, Quit Hop), then run this again." >&2
    exit 1
  fi
}

# team <app>: the Apple team id that app is signed with, or nothing (signed ad hoc, not signed, or not there).
team() {
  [ -d "$1" ] || return 0
  codesign -dv "$1" 2>&1 | sed -n 's/^TeamIdentifier=//p' | grep -E '^[A-Z0-9]{10}$' || true
}

# version <app>: its version, such as 1.0.210, or nothing.
version() {
  plutil -extract CFBundleShortVersionString raw -o - "$1/Contents/Info.plist" 2>/dev/null || true
}

# older <a> <b>: version a is lower than b, number by number (1.0.99 is lower than 1.0.210).
older() {
  [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n | head -n 1)" = "$1" ]
}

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
  quit_first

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
  # A download that stalls for a minute fails: after Update Hop nobody is there to stop it.
  curl -fsSL --retry 3 --connect-timeout 20 --speed-limit 1024 --speed-time 60 -o "$tmp/Hop.dmg" "$url"
  mkdir "$tmp/mnt"
  hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/mnt" "$tmp/Hop.dmg"

  # The new copy is whole before the old one moves away.
  rm -rf "$dir/.Hop.app.new" "$dir/.Hop.app.old"
  cp -R "$tmp/mnt/Hop.app" "$dir/.Hop.app.new"
  codesign --verify --deep --strict "$dir/.Hop.app.new"
  old=$(team "$dir/Hop.app")
  if [ -n "$old" ] && ! codesign --verify --deep --strict -R="anchor apple generic and identifier \"me.ashpect.hop\" and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = \"$old\"" "$dir/.Hop.app.new" 2>/dev/null; then
    echo "The new Hop is not signed by the same developer as the Hop that is here. Nothing was changed." >&2
    exit 1
  fi
  if [ -n "$old" ] && older "$(version "$dir/.Hop.app.new")" "$(version "$dir/Hop.app")"; then
    echo "The new Hop is older than the Hop that is here. Nothing was changed." >&2
    exit 1
  fi
  quit_first # again: Hop may have been opened during the download
  if [ -e "$dir/Hop.app" ] && ! mv "$dir/Hop.app" "$dir/.Hop.app.old"; then
    echo "macOS did not let the Hop in $dir be replaced. Nothing was changed. Drag that Hop to the Trash, then install Hop again." >&2
    exit 1
  fi
  if ! mv "$dir/.Hop.app.new" "$dir/Hop.app"; then
    if [ -e "$dir/.Hop.app.old" ]; then mv "$dir/.Hop.app.old" "$dir/Hop.app"; fi
    echo "macOS did not let the new Hop into $dir. The Hop that was there is back." >&2
    exit 1
  fi
  rm -rf "$dir/.Hop.app.old" || true

  echo "Hop $(defaults read "$dir/Hop.app/Contents/Info" CFBundleShortVersionString) is in $dir."
  open "$dir/Hop.app"
}

main "$@"
