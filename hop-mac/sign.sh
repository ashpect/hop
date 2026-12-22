#!/bin/sh
# Signs build/Hop.app with an Apple Developer ID, has Apple notarize it, and
# makes build/Hop.dmg from it, signed and notarized too. Then a Mac that
# downloaded Hop opens it without "Open Anyway". Only the release workflow runs
# this (.github/workflows/release.yml); hop-mac/README.md, "Signing".
#
# It needs HOP_SIGN_IDENTITY (the Developer ID Application certificate, by its
# hash or its name, in a keychain that codesign can use), and for Apple's
# notary an App Store Connect API key: APPLE_API_KEY_PATH (the .p8 file),
# APPLE_API_KEY_ID, and APPLE_API_ISSUER for a team key (empty for an
# individual key). It never runs the app.
set -eu

: "${HOP_SIGN_IDENTITY:?}" "${APPLE_API_KEY_PATH:?}" "${APPLE_API_KEY_ID:?}"
root=$(cd "$(dirname "$0")/.." && pwd)
app="$root/build/Hop.app"
dmg="$root/build/Hop.dmg"
work=$(mktemp -d "$root/build/.hop-sign.XXXXXX")
trap 'rm -rf "$work"' EXIT

sign() { codesign --force --timestamp --sign "$HOP_SIGN_IDENTITY" "$@"; }

# notary <notarytool's own words>: with the key.
notary() {
  if [ -n "${APPLE_API_ISSUER:-}" ]; then
    xcrun notarytool "$@" --key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER"
  else
    xcrun notarytool "$@" --key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY_ID"
  fi
}

# field <name>: that field of Apple's last answer, or nothing.
field() { plutil -extract "$1" raw -o - "$work/notary.json" 2>/dev/null || true; }

# notarize <file>: sends it to Apple, waits, and fails unless Apple accepted it.
# The submission's id is printed before the wait, so a wait that runs out can
# be looked up later: Apple can hold a new account's first ones for hours.
notarize() {
  notary submit "$1" --output-format json > "$work/notary.json" || true
  cat "$work/notary.json"; echo
  id=$(field id)
  if [ -z "$id" ]; then
    echo "Apple's notary did not take $(basename "$1")." >&2
    return 1
  fi
  echo "notary submission $id: waiting for Apple"
  notary wait "$id" --timeout 2h30m --output-format json > "$work/notary.json" || true
  cat "$work/notary.json"; echo
  status=$(field status)
  [ "$status" = "Accepted" ] && return 0
  echo "Apple did not notarize $(basename "$1"): ${status:-no answer in time}" >&2
  notary log "$id" >&2 || true
  return 1
}

echo "==> signing with the Developer ID"
# The hardened runtime is what Apple's notary asks of every program.
sign --options runtime "$app/Contents/Resources/hop"
sign --options runtime "$app"
codesign --verify --deep --strict "$app"

echo "==> Apple notarizes the app"
ditto -c -k --keepParent "$app" "$work/Hop.zip"
notarize "$work/Hop.zip"
# The ticket goes into the app, so a Mac with no network can check it too.
xcrun stapler staple "$app"

echo "==> build/Hop.dmg, signed and notarized"
"$root/hop-mac/dmg.sh" "$app" "$dmg"
sign "$dmg"
notarize "$dmg"
xcrun stapler staple "$dmg"

echo "==> what macOS says of them"
spctl --assess --type execute -vv "$app"
spctl --assess --type open --context context:primary-signature -vv "$dmg"
xcrun stapler validate "$app"
xcrun stapler validate "$dmg"
echo "==> done"
