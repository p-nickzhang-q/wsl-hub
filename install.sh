#!/usr/bin/env bash
# WSL Hub installer — downloads the latest release binary for this architecture,
# installs `wh` into ~/.local/bin and sets up the shell wrapper so `wh` cds to
# the directory you exit in.
#
#   curl -fsSL https://github.com/p-nickzhang-q/wsl-hub/releases/latest/download/install.sh | bash
#
# Env overrides: WSL_HUB_REPO, WSL_HUB_VERSION (e.g. 0.1.0), WSL_HUB_BASE_URL
set -euo pipefail

REPO="${WSL_HUB_REPO:-p-nickzhang-q/wsl-hub}"
VERSION="${WSL_HUB_VERSION:-latest}"

case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "wsl-hub: 不支持的架构 $(uname -m)（支持 x86_64 / arm64）" >&2; exit 1 ;;
esac

if [ -n "${WSL_HUB_BASE_URL:-}" ]; then
  BASE="$WSL_HUB_BASE_URL"
elif [ "$VERSION" = "latest" ]; then
  BASE="https://github.com/$REPO/releases/latest/download"
else
  VERSION="${VERSION#v}"
  BASE="https://github.com/$REPO/releases/download/v$VERSION"
fi
ASSET="wsl-hub-linux-$ARCH.tar.gz"
URL="$BASE/$ASSET"

BIN_DIR="$HOME/.local/bin"
DATA_DIR="$HOME/.local/share/wsl-hub"
mkdir -p "$BIN_DIR" "$DATA_DIR"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "==> 下载 $URL"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL --retry 2 "$URL" -o "$TMP/$ASSET"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$TMP/$ASSET" "$URL"
else
  echo "wsl-hub: 需要 curl 或 wget" >&2; exit 1
fi

tar -xzf "$TMP/$ASSET" -C "$TMP"
install -Dm755 "$TMP/wh" "$BIN_DIR/wh"
install -Dm644 "$TMP/wh.sh" "$DATA_DIR/wh.sh"
install -Dm644 "$TMP/README.md" "$DATA_DIR/README.md"

# Source the shell wrapper from bash/zsh rc files (idempotent).
LINE="source \"$DATA_DIR/wh.sh\""
for RC in "$HOME/.bashrc" "$HOME/.zshrc"; do
  [ -e "$RC" ] || continue
  if ! grep -qF "$DATA_DIR/wh.sh" "$RC" 2>/dev/null; then
    printf '\n# wsl-hub (wh)\n%s\n' "$LINE" >> "$RC"
    echo "==> 已把 wh shell 包装写入 $RC"
  fi
done

echo "==> 安装完成：$BIN_DIR/wh  ($("$BIN_DIR/wh" --version))"
echo "    新开终端或执行: source \"$DATA_DIR/wh.sh\""
echo "    然后运行: wh"
