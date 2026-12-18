#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist
VERSION="${VERSION:-2.6.4}"
LDFLAGS="-s -w -X github.com/dzshowrav/dz-harness/internal/version.Version=${VERSION}"

targets=(
  "android/arm64"
  "linux/arm64"
  "linux/amd64"
  "darwin/arm64"
  "darwin/amd64"
  "windows/amd64"
)

for target in "${targets[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  ext=""
  if [ "$GOOS" = "windows" ]; then
    ext=".exe"
  fi
  out="dist/dz-harness-${GOOS}-${GOARCH}${ext}"
  echo "Building ${out}..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="$LDFLAGS" -o "$out" ./cmd/dz-harness
done

echo "Build artifacts in dist/:"
ls -lh dist/
