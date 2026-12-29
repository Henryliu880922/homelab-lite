#!/bin/sh
# Builds release/homelab-lite-arm64.tar.gz.
set -eu
cd "$(dirname "$0")/../.."
OUT=release/homelab-lite
rm -rf release dist-lite
mkdir -p "$OUT"
npx vite build -c lite/vite.config.ts
find dist-lite -type f -exec gzip -9 -n {} \;
(cd agent && CGO_ENABLED=0 GOOS=linux GOARCH="${GOARCH:-arm64}" go build -trimpath -ldflags "-s -w" -o "../$OUT/homelab-lite" ./cmd/lite)
cp -r dist-lite "$OUT/dist"
cp LICENSE deploy/lite/OUI-LICENSE deploy/lite/THIRD-PARTY-NOTICES deploy/lite/README.md deploy/lite/install.sh deploy/lite/homelab-lite.init "$OUT/"
(cd "$OUT" && find . -type f ! -name SHA256SUMS | sort | xargs sha256sum >SHA256SUMS)
# Plain format: no macOS file attributes, which the tar on the router does not know.
COPYFILE_DISABLE=1 tar --format=ustar --no-xattrs --owner=0 --group=0 -C release -czf "release/homelab-lite-${GOARCH:-arm64}.tar.gz" homelab-lite
ls -l release
