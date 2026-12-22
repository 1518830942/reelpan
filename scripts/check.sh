#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "==> [1/5] Shell 脚本语法检查"
bash -n scripts/*.sh

echo "==> [2/5] 架构红线与公开仓库洁净度静态守卫"
# 1) 内部业务包严禁绕过 netrouter 直接使用 http.DefaultClient / http.Get / http.Post
if grep -rnE 'http\.(DefaultClient|Get|Post|Head)\b' cmd/ internal/ --exclude='*_test.go' | grep -v 'netrouter'; then
  echo "ERROR: 检测到绕过 netrouter 的直接 HTTP 调用，违反国内外分流铁律！" >&2
  exit 1
fi
# 2) 物理确认已移除成人/纯种子插件目录
for banned in javdb u3c3 thepiratebay nyaa; do
  if [ -d "third_party/pansou/plugin/$banned" ]; then
    echo "ERROR: 检测到未清理的禁用插件目录 third_party/pansou/plugin/$banned" >&2
    exit 1
  fi
done
# 3) 前端界面严禁残留“刷新重搜”双按钮或内部代号
if [ -d web/src ]; then
  if grep -rnE '刷新重搜|TMDB API Key|pansou:plugin:|Artideck|OINK' web/src/ --exclude='*.test.*'; then
    echo "ERROR: 前端源码中检测到违规双按钮、假配置或内部开发代号！" >&2
    exit 1
  fi
  # 拦截 Tailwind v3 中不存在的 v4 工具类名（如 h-13、h-15、aspect-2/3、shadow-xs、shadow-2xs、backdrop-blur-2xs、ring-3）
  if grep -rnE '\b(h-13|h-15|w-76|aspect-2/3|shadow-2?xs|backdrop-blur-2?xs|ring-3|bg-linear-to-)\b' web/src/ --exclude='*.test.*'; then
    echo "ERROR: 前端源码中检测到 Tailwind v3 不支持的类名，会导致移动端样式静默失效！" >&2
    exit 1
  fi
fi
# 4) 公开仓库隐私路径与本机宿主用户名泄露检查
CURRENT_USER="${USER:-$(id -un)}"
if [ -n "$CURRENT_USER" ] && grep -rnF "/Users/${CURRENT_USER}" README.md CHANGELOG.md docs/ cmd/ internal/ web/src/ scripts/ --exclude='check.sh' 2>/dev/null; then
  echo "ERROR: 检测到硬编码的本机用户绝对路径，公开仓库严禁包含！" >&2
  exit 1
fi

echo "==> [3/5] 前端类型检查、单元测试与生产打包"
(
  cd web
  [ -d node_modules ] || npm install
  npx tsc --noEmit
  npm test -- --run
  npm run build
)
test -f web/dist/index.html

echo "==> [4/5] Go 代码格式、静态分析与竞态单元测试"
unformatted="$(gofmt -l cmd internal embed.go)"
if [ -n "$unformatted" ]; then
  echo "ERROR: 以下 Go 文件未格式化：" >&2
  echo "$unformatted" >&2
  exit 1
fi
go vet ./cmd/... ./internal/... .
go test -race ./internal/...

echo "==> [5/5] 单二进制内嵌前端编译验证 (CGO_ENABLED=0)"
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o bin/reelpan.tmp ./cmd/reelpan
mv -f bin/reelpan.tmp bin/reelpan
test -x bin/reelpan

echo "ALL CHECKS PASSED."
