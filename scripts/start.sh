#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export REELPAN_HOST="${REELPAN_HOST:-0.0.0.0}"
export REELPAN_PORT="${REELPAN_PORT:-8787}"
export REELPAN_DATA_DIR="${REELPAN_DATA_DIR:-$ROOT_DIR/data}"

mkdir -p "$ROOT_DIR/bin" "$REELPAN_DATA_DIR"
REBUILD="${REELPAN_REBUILD:-0}"

web_needs_build() {
  local idx="$ROOT_DIR/web/dist/index.html"
  [ "$REBUILD" = "1" ] || [ ! -f "$idx" ] && return 0
  [ "$ROOT_DIR/web/index.html" -nt "$idx" ] && return 0
  [ "$ROOT_DIR/web/package.json" -nt "$idx" ] && return 0
  find "$ROOT_DIR/web/src" -type f ! -name '*.test.*' ! -name '*.spec.*' -newer "$idx" -print -quit 2>/dev/null | grep -q .
}

if [ -f "$ROOT_DIR/web/package.json" ] && web_needs_build; then
  echo "[reelpan] 正在构建前端界面..."
  (cd "$ROOT_DIR/web" && { [ -d node_modules ] || npm install; } && npm run build)
fi

BIN_PATH="$ROOT_DIR/bin/reelpan"
go_needs_build() {
  [ "$REBUILD" = "1" ] || [ ! -x "$BIN_PATH" ] && return 0
  [ "$ROOT_DIR/go.mod" -nt "$BIN_PATH" ] && return 0
  [ -f "$ROOT_DIR/web/dist/index.html" ] && [ "$ROOT_DIR/web/dist/index.html" -nt "$BIN_PATH" ] && return 0
  find "$ROOT_DIR/cmd" "$ROOT_DIR/internal" "$ROOT_DIR/third_party" -name '*.go' ! -name '*_test.go' -newer "$BIN_PATH" -print -quit 2>/dev/null | grep -q .
}

if go_needs_build; then
  echo "[reelpan] 正在编译单二进制程序（内嵌前端与多源聚合搜索引擎）..."
  CGO_ENABLED=0 go build -trimpath -o "$BIN_PATH" ./cmd/reelpan
fi

echo "[reelpan] 影盘 ReelPan 已启动：http://127.0.0.1:${REELPAN_PORT} （局域网设备可直接用本机局域网 IP:${REELPAN_PORT} 访问）"
exec "$BIN_PATH"
