#!/bin/sh
# Builds the two device binaries and SHA256SUMS into bin/, beside a copy of addon.json. VERSION (a tag,
# vX.Y.Z) must be addon.json's version when it is given.
set -eu
cd "$(dirname "$0")"
if [ -n "${VERSION:-}" ]; then
	want=$(sed -n 's/^  "version": "\(.*\)",$/\1/p' addon.json)
	[ "v$want" = "$VERSION" ] || { echo "tag $VERSION, but addon.json says $want" >&2; exit 1; }
fi
rm -rf bin && mkdir bin
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/techo5-mira-arm .
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/techo5-mira-arm64 .
cp addon.json bin/
(cd bin && sha256sum techo5-mira-arm techo5-mira-arm64 addon.json > SHA256SUMS)
cat bin/SHA256SUMS
