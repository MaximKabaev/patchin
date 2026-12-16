#!/bin/bash
# Signs and notarizes the Mac app of a published release. Runs on a Mac that has
# the Developer ID certificate, over SSH if needed:
#   mac-sign.sh VERSION TEAM_ID < credentials
# credentials has up to three lines: the Mac login password (unlocks the keychain
# for this connection only), the Apple ID, and an app-specific password. The last two
# are needed once; they are then kept in the keychain as the profile "patchin-notary".
# Result: ~/Library/Caches/patchin-sign/PatchIn-mac.zip
set -euo pipefail
version=${1:?version} team=${2:?team id}
profile=patchin-notary
IFS= read -r keychain_password || true
IFS= read -r apple_id || true
IFS= read -r app_password || true
keychain=$HOME/Library/Keychains/login.keychain-db

if [ -n "$keychain_password" ]; then
  q=${keychain_password//\\/\\\\}; q=${q//\"/\\\"}
  # Through stdin, so the password never shows up in the process list.
  printf 'unlock-keychain -p "%s" "%s"\n' "$q" "$keychain" | security -i >/dev/null 2>&1 || true
  unset q keychain_password
  security show-keychain-info "$keychain" >/dev/null 2>&1 || { echo "the keychain did not unlock: wrong Mac password?" >&2; exit 10; }
fi

dir=$HOME/Library/Caches/patchin-sign
rm -rf "$dir" && mkdir -p "$dir" && cd "$dir"
base=https://github.com/MaximKabaev/patchin/releases/download/$version
curl -fsSLO "$base/PatchIn-mac.zip" && curl -fsSLO "$base/SHA256SUMS"
grep PatchIn-mac.zip SHA256SUMS | shasum -a 256 -c
unzip -q PatchIn-mac.zip && rm PatchIn-mac.zip

id=$(security find-identity -v -p codesigning | awk -v t="($team)" '/Developer ID Application/ && index($0, t) {print $2; exit}')
[ -n "$id" ] || { echo "no Developer ID Application certificate for team $team" >&2; exit 11; }
codesign --force --options runtime --timestamp --sign "$id" PatchIn.app || { echo "codesign could not use the key" >&2; exit 12; }
codesign --verify --strict --verbose PatchIn.app

if [ -n "$apple_id" ]; then
  xcrun notarytool store-credentials "$profile" --apple-id "$apple_id" --team-id "$team" --password "$app_password" >/dev/null ||
    { echo "Apple refused the Apple ID or app-specific password" >&2; exit 13; }
  unset app_password
fi
zip -qry notarize.zip PatchIn.app
# Some networks cut the upload on one of Apple's two routes, so try both.
for route in "" --no-s3-acceleration "" --no-s3-acceleration; do
  xcrun notarytool submit notarize.zip --keychain-profile "$profile" $route --wait --timeout 30m 2>&1 | cut -c1-300 | tee notary.txt || true
  if grep -q 'status:' notary.txt; then break; fi
  sleep 5
done
if ! grep -q 'status: Accepted' notary.txt; then
  sub=$(awk '/^ *id:/{print $2; exit}' notary.txt)
  [ -z "$sub" ] || xcrun notarytool log "$sub" --keychain-profile "$profile"
  exit 14
fi
xcrun stapler staple PatchIn.app
spctl --assess --type execute --verbose PatchIn.app
zip -qry PatchIn-mac.zip PatchIn.app
echo "signed: $dir/PatchIn-mac.zip"
# Next: replace the file in the release, set mac_signed in meta.json, refresh SHA256SUMS, run deploy.sh.
