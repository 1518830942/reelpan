#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ ! -x "$ROOT_DIR/bin/reelpan" ] || [ ! -f "$ROOT_DIR/web/dist/index.html" ]; then
  echo "[verify] 先构建最新内嵌二进制..."
  "$ROOT_DIR/scripts/check.sh"
fi

TMP_WORK="$(mktemp -d)"
TMP_DATA="$TMP_WORK/isolated-data"
PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_WORK"
}
trap cleanup EXIT INT TERM

echo "==> [Verify 1/5] 清空环境变量 (env -i) + 外部任意目录直接裸跑单二进制"
(
  cd "$TMP_WORK"
  exec env -i HOME="$HOME" PATH="/usr/bin:/bin:/usr/sbin:/sbin" \
    REELPAN_HOST="127.0.0.1" REELPAN_PORT="$PORT" REELPAN_DATA_DIR="$TMP_DATA" \
    "$ROOT_DIR/bin/reelpan" >"$TMP_WORK/server.log" 2>&1
) &
SERVER_PID=$!

BASE_URL="http://127.0.0.1:${PORT}"
for _ in $(seq 1 40); do
  if curl --noproxy '*' -fsS "$BASE_URL/api/v1/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.25
done

curl --noproxy '*' -fsS "$BASE_URL/api/v1/health" | python3 -c '
import json, sys
d = json.load(sys.stdin)
assert d.get("ok") is True, d
assert d.get("builtin_engine") is True, d
print("  health OK:", d)
'

echo "==> [Verify 2/5] 内嵌前端页面直出 (零外部 dist 依赖) 与安全防护探针"
HTML="$(curl --noproxy '*' -fsS "$BASE_URL/discovery?main=movie_underrated")"
echo "$HTML" | grep -q 'lang="zh-CN"'
test ! -d "$TMP_WORK/data" # 确保未在外部当前工作目录乱建未预期 data 目录（已严格写入 REELPAN_DATA_DIR）

# SSRF 拦截 (403) + 跨站 CSRF 拦截 (403) + 局域网同源放行 (200) + 空 JSON 备份防误清拦截 (400)
SSRF_CODE="$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "$BASE_URL/api/v1/image-proxy?url=http://127.0.0.1:${PORT}/api/v1/health")"
[ "$SSRF_CODE" = "403" ] || { echo "SSRF probe expected 403, got $SSRF_CODE" >&2; exit 1; }

CSRF_CODE="$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' -X POST -H 'Origin: https://evil.example.com' -H 'Content-Type: application/json' -d '{"title":"test"}' "$BASE_URL/api/v1/library/wishes")"
[ "$CSRF_CODE" = "403" ] || { echo "CSRF probe expected 403, got $CSRF_CODE" >&2; exit 1; }

LAN_CODE="$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' -X POST -H "Origin: http://192.168.1.88:${PORT}" -H "Host: 192.168.1.88:${PORT}" -H 'Content-Type: application/json' -d '{"title":"控方证人","note":"经典悬疑"}' "$BASE_URL/api/v1/library/wishes")"
[ "$LAN_CODE" = "200" ] || [ "$LAN_CODE" = "201" ] || { echo "LAN same-origin probe expected 200, got $LAN_CODE" >&2; exit 1; }

WIPE_CODE="$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d '{}' "$BASE_URL/api/v1/settings/restore?replace=true")"
[ "$WIPE_CODE" = "400" ] || { echo "Anti-wipe probe expected 400, got $WIPE_CODE" >&2; exit 1; }

echo "==> [Verify 3/5] 国内外双路网络诊断、豆瓣冷门佳片 / 猫眼票房 / Bangumi 新番与海报防盗链"
python3 - "$BASE_URL" <<'PY'
import json, sys, urllib.request, urllib.parse

base = sys.argv[1]
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

def get_json(path, method="GET", body=None):
    data = None if body is None else json.dumps(body).encode("utf-8")
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    with opener.open(req, timeout=20) as resp:
        return json.loads(resp.read().decode("utf-8"))

diag = get_json("/api/v1/settings/diagnose", method="POST", body={})
assert diag["direct_probe"]["ok"], f"Domestic direct failed: {diag}"
assert diag["overseas_probe"]["ok"], f"Overseas proxy failed: {diag}"
print(f"  双路分流正常: 国内直连 {diag['direct_probe']['latency_ms']}ms | 海外({diag['proxy_source']}) {diag['overseas_probe']['latency_ms']}ms")

for chart in ["movie_underrated", "maoyan_boxoffice", "bangumi_calendar"]:
    page = get_json(f"/api/v1/discovery/items?main={chart}&limit=10")
    items = page.get("items") or []
    assert len(items) >= 5, f"{chart} returned too few items: {len(items)}"
    poster = items[0].get("poster_url", "")
    assert poster.startswith("http"), f"{chart} missing clean poster_url: {items[0]}"
    proxy_url = f"{base}/api/v1/image-proxy?url={urllib.parse.quote(poster, safe='')}"
    with opener.open(proxy_url, timeout=15) as img_resp:
        raw = img_resp.read()
        csp = img_resp.headers.get("Content-Security-Policy", "")
        assert img_resp.status == 200 and len(raw) > 500, f"{chart} poster proxy failed"
        assert "sandbox" in csp, f"missing CSP sandbox: {csp}"
    print(f"  榜单与海报验证通过: {chart} ({len(items)} 条, 首图 {len(raw)} bytes)")

sug = get_json("/api/v1/search/suggest?q=xingjichuanyue&limit=5")
titles = [x.get("title", "") for x in sug.get("items", [])]
assert any("星际穿越" in t for t in titles), f"Pinyin suggest failed: {titles}"
print("  拼音联想验证通过: xingjichuanyue ->", titles[:3])
PY

echo "==> [Verify 4/5] 片单持久化、纯净图片地址剥离与重启后留存"
python3 - "$BASE_URL" <<'PY'
import json, sys, urllib.request

base = sys.argv[1]
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

payload = {
    "media_id": "1292052",
    "source": "douban",
    "media_type": "movie",
    "title": "肖申克的救赎",
    "poster_url": base + "/api/v1/image-proxy?url=https%3A%2F%2Fimg2.doubanio.com%2Fview%2Fphoto%2Fs_ratio_poster%2Fpublic%2Fp480747492.jpg",
    "status": "want",
    "note": "验证持久化"
}
req = urllib.request.Request(base + "/api/v1/library/watchlist", data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}, method="POST")
with opener.open(req, timeout=10) as r:
    saved = json.loads(r.read().decode())["item"]
    assert saved["poster_url"].startswith("https://img2.doubanio.com/"), saved

with opener.open(base + "/api/v1/settings/backup", timeout=10) as r:
    backup = json.loads(r.read().decode())
    assert backup["app"] == "reelpan" and len(backup["watchlist"]) == 1
    assert "/api/v1/image-proxy" not in json.dumps(backup)
print("  片单与纯净备份校验通过")
PY

echo "==> [Verify 5/5] 非顶流老片实网 SSE 流式检索与百度网盘供给/排序核验（《无人生还》《黑洞频率》）"
python3 - "$BASE_URL" <<'PY'
import json, re, sys, urllib.parse, urllib.request

base = sys.argv[1]
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

for kw in ["无人生还", "黑洞频率"]:
    url = f"{base}/api/v1/search/stream?keyword={urllib.parse.quote(kw)}"
    items_by_id = {}
    done_stats = None
    with opener.open(url, timeout=35) as resp:
        event_type = ""
        while True:
            line = resp.readline()
            if not line:
                break
            text = line.decode("utf-8", errors="replace").strip()
            if text.startswith("event:"):
                event_type = text[6:].strip()
            elif text.startswith("data:"):
                payload = json.loads(text[5:].strip())
                for it in payload.get("items") or []:
                    items_by_id[it["id"]] = it
                if payload.get("type") == "done" or event_type == "done":
                    done_stats = payload.get("stats")
                    break
    assert done_stats is not None, f"SSE stream for {kw} did not emit done"
    items = list(items_by_id.values())
    baidu_items = [x for x in items if x.get("drive_type") == "baidu"]
    assert len(items) >= 25, f"{kw} total recall too low: {len(items)}"
    assert len(baidu_items) >= 3, f"{kw} baidu recall too low: {len(baidu_items)}"
    # 校验无中文粘连污染链接
    for it in items:
        u = it.get("share_url", "")
        assert "%E6%8F%90%E5%8F%96%E7%A0%81" not in u.upper(), f"Glued Chinese in URL: {u}"
        assert not re.search(r"[\u4e00-\u9fff]", u), f"Raw Chinese in URL: {u}"
    # 校验首条必须是影视正片，不能是有声书/电子书或无关电影
    primary = [x for x in items if x.get("match_level") != "mention"]
    primary.sort(key=lambda x: x.get("score", 0), reverse=True)
    top1 = primary[0]["title"]
    assert "有声" not in top1 and "电子书" not in top1, f"Non-video ranked #1 for {kw}: {top1}"
    print(f"  实网检索通过 [{kw}]: 总计 {len(items)} 条 (百度 {len(baidu_items)} 条), Top1 = {top1}")
PY

chmod +x "$ROOT_DIR/scripts/"*.sh 2>/dev/null || true
echo "ALL LIVE VERIFICATIONS PASSED."
