#!/usr/bin/env bash
set -euo pipefail
: "${VERSION:?set VERSION}"
: "${ARCH:=amd64}"
[[ $ARCH == amd64 || $ARCH == arm64 ]]
runtime_output=$(mktemp -d)
trap 'rm -rf "$runtime_output"' EXIT
docker buildx build --platform "linux/$ARCH" -f tools/reauth-runtime-z/Dockerfile \
  --output "type=local,dest=$runtime_output" .
mkdir -p reauth-output
archive="reauth-output/sub2api-reauth_${VERSION}_linux_${ARCH}.tar.gz"
tar --dereference -czf "$archive" -C "$runtime_output" .
sha256sum "$archive" | awk '{print $1 "  " $2}' > "${archive}.sha256"
cat "${archive}.sha256"
