#!/bin/sh
# Makes a disk image that holds the given Hop.app and a link to Applications.
# Usage: hop-mac/dmg.sh <Hop.app> <the disk image to write>
set -eu

app=$1
out=$2
work=$(mktemp -d "${TMPDIR:-/tmp}/hop-dmg.XXXXXX")
trap 'rm -rf "$work"' EXIT
mkdir "$work/dmg"
cp -R "$app" "$work/dmg/Hop.app"
ln -s /Applications "$work/dmg/Applications"
hdiutil create -quiet -volname Hop -srcfolder "$work/dmg" -format UDZO -ov "$work/Hop.dmg"
hdiutil verify -quiet "$work/Hop.dmg"
mv -f "$work/Hop.dmg" "$out"
