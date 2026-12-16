#!/bin/sh
# Builds build/Hop.app and build/Hop.dmg at the repo root from nothing.
# Usage: hop-mac/build.sh [--no-dmg]
set -eu

dmg=1
[ "${1:-}" = "--no-dmg" ] && dmg=0
root=$(cd "$(dirname "$0")/.." && pwd)
mac="$root/hop-mac"
mkdir -p "$root/build"
work=$(mktemp -d "$root/build/.hop-app.XXXXXX")
trap 'rm -rf "$work"' EXIT
app="$work/Hop.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
version="1.0.$(git -C "$root" rev-list --count HEAD 2>/dev/null || echo 0)"

echo "==> the client (hop) for arm64 and x86_64"
for arch in arm64 amd64; do
  (cd "$root/hop-client" && GOOS=darwin GOARCH=$arch CGO_ENABLED=0 GOFLAGS=-mod=readonly \
    go build -trimpath -o "$work/hop-$arch" ./cmd/hop)
done
lipo -create -output "$app/Contents/Resources/hop" "$work/hop-arm64" "$work/hop-amd64"

echo "==> the app (React)"
(cd "$root/hop-frontend" && { [ -d node_modules ] || npm ci; } && npm run build)
cp -R "$root/hop-frontend/dist" "$app/Contents/Resources/app"

echo "==> the shell (Swift) for arm64 and x86_64"
for arch in arm64 x86_64; do
  xcrun swiftc -O -swift-version 6 -warnings-as-errors -target "$arch-apple-macos14.0" \
    -o "$work/Hop-$arch" "$mac/Logic.swift" "$mac/Child.swift" "$mac/App.swift" "$mac/main.swift"
done
lipo -create -output "$app/Contents/MacOS/Hop" "$work/Hop-arm64" "$work/Hop-x86_64"

echo "==> the icon"
xcrun swiftc -O -swift-version 6 -warnings-as-errors -o "$work/icon" "$mac/icon.swift"
"$work/icon" "$work/AppIcon.iconset"
iconutil -c icns -o "$app/Contents/Resources/AppIcon.icns" "$work/AppIcon.iconset"

echo "==> Info.plist (version $version)"
cp "$mac/Info.plist" "$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"

echo "==> signing ad hoc"
codesign --force --sign - "$app/Contents/Resources/hop"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"

echo "==> build/Hop.app"
rm -rf "$root/build/Hop.app.old"
[ -d "$root/build/Hop.app" ] && mv "$root/build/Hop.app" "$root/build/Hop.app.old"
mv "$app" "$root/build/Hop.app"
rm -rf "$root/build/Hop.app.old"

if [ "$dmg" = 1 ]; then
  echo "==> build/Hop.dmg"
  mkdir "$work/dmg"
  cp -R "$root/build/Hop.app" "$work/dmg/Hop.app"
  ln -s /Applications "$work/dmg/Applications"
  hdiutil create -quiet -volname Hop -srcfolder "$work/dmg" -format UDZO -ov "$work/Hop.dmg"
  hdiutil verify -quiet "$work/Hop.dmg"
  mv -f "$work/Hop.dmg" "$root/build/Hop.dmg"
fi
echo "==> done"
