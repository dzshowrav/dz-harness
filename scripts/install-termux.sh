#!/data/data/com.termux/files/usr/bin/env bash
set -euo pipefail

PREFIX="${PREFIX:-/data/data/com.termux/files/usr}"
BIN_DIR="${PREFIX}/bin"

echo "[DZ HARNESS] Building single static binary for Termux (android/arm64)..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BIN_DIR}/dz-harness" ./cmd/dz-harness
ln -sf "${BIN_DIR}/dz-harness" "${BIN_DIR}/opencode"

echo "[DZ HARNESS] Installed:"
echo "  Binary:  ${BIN_DIR}/dz-harness"
echo "  Symlink: ${BIN_DIR}/opencode -> dz-harness"
"${BIN_DIR}/dz-harness" --version
