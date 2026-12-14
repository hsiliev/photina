#!/usr/bin/env bash
# Builds the Linux binaries (amd64 and arm64) from ./src into the repository
# root. They are committed, so a clone works without a Go toolchain.
set -Eeuo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
command -v go >/dev/null || { echo 'error: go is required' >&2; exit 1; }
cd -- "$root"
for arch in amd64 arm64; do
  echo "Building photina-linux-$arch"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags '-s -w' -o "$root/photina-linux-$arch" ./src
  # Record the hash so the launcher can verify the binary (see ./photina).
  (cd "$root" && printf '%s\ntag=local\n' "$(sha256sum "photina-linux-$arch")" > "photina-linux-$arch.release")
done
