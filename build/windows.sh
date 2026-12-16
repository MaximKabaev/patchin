#!/bin/bash
# Builds dist/PatchIn-windows.exe on any system.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: build/windows.sh VERSION}
mkdir -p dist
# The manifest matters: without it Windows may treat a program whose name
# contains "patch" as an installer and demand admin rights.
(cd cmd/patchin-helper && rm -f *.syso && go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 \
  --icon ../../build/icon.png --manifest gui --product-name PatchIn --file-description PatchIn \
  --original-filename PatchIn.exe --product-version "${version#v}" --file-version "${version#v}")
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" \
  -o dist/PatchIn-windows.exe ./cmd/patchin-helper
rm -f cmd/patchin-helper/*.syso
