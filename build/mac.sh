#!/bin/bash
# Builds dist/PatchIn-mac.zip. Runs on macOS. Signs and notarizes when the
# signing variables are set, otherwise makes an ad-hoc signed app.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: build/mac.sh VERSION}
app=dist/mac/PatchIn.app
rm -rf dist/mac && mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"

for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "dist/mac/patchin-$arch" ./cmd/patchin-helper
done
lipo -create -output "$app/Contents/MacOS/patchin" dist/mac/patchin-arm64 dist/mac/patchin-amd64

set=dist/mac/icon.iconset && mkdir -p $set
for s in 16 32 128 256 512; do
  sips -z $s $s build/icon.png --out $set/icon_${s}x${s}.png >/dev/null
  sips -z $((s*2)) $((s*2)) build/icon.png --out $set/icon_${s}x${s}@2x.png >/dev/null
done
iconutil -c icns -o "$app/Contents/Resources/icon.icns" $set
sed "s/@VERSION@/${version#v}/g" build/Info.plist > "$app/Contents/Info.plist"

signed=false
if [ -n "${MACOS_CERT_P12:-}" ]; then
  work=$(mktemp -d); trap 'security delete-keychain "$work/k.keychain" 2>/dev/null || true; rm -rf "$work"' EXIT
  pass=$(uuidgen)
  printf %s "$MACOS_CERT_P12" | base64 -d > "$work/cert.p12"
  security create-keychain -p "$pass" "$work/k.keychain"
  security unlock-keychain -p "$pass" "$work/k.keychain"
  security import "$work/cert.p12" -k "$work/k.keychain" -P "$MACOS_CERT_PASSWORD" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple: -s -k "$pass" "$work/k.keychain" >/dev/null
  security list-keychains -d user -s "$work/k.keychain" login.keychain
  id=$(security find-identity -v -p codesigning "$work/k.keychain" | awk '/Developer ID Application/{print $2; exit}')
  [ -n "$id" ] || { echo "no Developer ID Application certificate in the .p12" >&2; exit 1; }
  codesign --force --options runtime --timestamp --sign "$id" "$app"
  printf %s "$APPLE_API_KEY_P8" > "$work/key.p8"
  (cd dist/mac && zip -qry notarize.zip PatchIn.app)
  xcrun notarytool submit dist/mac/notarize.zip --key "$work/key.p8" --key-id "$APPLE_API_KEY_ID" \
    --issuer "$APPLE_API_ISSUER" --wait --timeout 30m | tee "$work/notary.txt"
  grep -q 'status: Accepted' "$work/notary.txt"
  xcrun stapler staple "$app"
  spctl --assess --type execute --verbose "$app"
  signed=true
else
  codesign --force --sign - "$app"
fi
codesign --verify --strict --verbose "$app"
(cd dist/mac && rm -f ../PatchIn-mac.zip && zip -qry ../PatchIn-mac.zip PatchIn.app)
echo $signed > dist/mac-signed
