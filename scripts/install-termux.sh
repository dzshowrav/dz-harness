#!/data/data/com.termux/files/usr/bin/env bash
set -euo pipefail

PREFIX="${PREFIX:-/data/data/com.termux/files/usr}"
BIN_DIR="${BIN_DIR:-${PREFIX}/bin}"

for arg in "$@"; do
  case "$arg" in
    --no-browser) SKIP_BROWSER=1 ;;
  esac
done

echo "[DZ HARNESS] Building single static binary for Termux (android/arm64)..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BIN_DIR}/dz-harness" ./cmd/dz-harness

if [[ "${SKIP_BROWSER:-0}" != "1" ]] && command -v pkg >/dev/null 2>&1; then
  if ! command -v chromium-browser >/dev/null 2>&1 && ! command -v chromium >/dev/null 2>&1; then
    echo "[DZ HARNESS] Installing Termux x11-repo + chromium for built-in Playwright MCP..."
    DEBIAN_FRONTEND=noninteractive pkg update -y || true
    DEBIAN_FRONTEND=noninteractive pkg install -y -o Dpkg::Options::="--force-confold" x11-repo
    DEBIAN_FRONTEND=noninteractive pkg update -y || true
    DEBIAN_FRONTEND=noninteractive pkg install -y -o Dpkg::Options::="--force-confold" chromium
  fi
fi

echo "[DZ HARNESS] Installed:"
echo "  Binary:  ${BIN_DIR}/dz-harness"
if p=$(command -v chromium-browser 2>/dev/null || command -v chromium 2>/dev/null); then
  echo "  Browser: ${p} (Playwright MCP ready)"
fi
"${BIN_DIR}/dz-harness" --version
