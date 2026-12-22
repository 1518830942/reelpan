package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1518830942/reelpan/internal/checker"
	"github.com/1518830942/reelpan/internal/config"
	"github.com/1518830942/reelpan/internal/engine"
	"github.com/1518830942/reelpan/internal/imgproxy"
	"github.com/1518830942/reelpan/internal/media"
	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir, store.DefaultSettings("", false))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	router := netrouter.NewRouter("")
	mediaSvc := media.NewService(st, router)
	ip, err := imgproxy.New(dir, router)
	if err != nil {
		t.Fatalf("imgproxy: %v", err)
	}
	eng, err := engine.New(st, router, engine.Options{
		DataDir:              dir,
		EnableEmbeddedPanSou: false,
	})
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })

	chk := checker.New(dir, st, router)
	t.Cleanup(func() { _ = chk.Close() })

	srv, err := New(Dependencies{
		Config:          config.Config{DataDir: dir, EnableBuiltinPS: false},
		Store:           st,
		Router:          router,
		Media:           mediaSvc,
		Engine:          eng,
		Checker:         chk,
		ImgProxy:        ip,
		BuiltinPSActive: false,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, st
}

func TestServerSecurityLANAndCRUD(t *testing.T) {
	srv, st := newTestServer(t)

	// 0. /api/v1/search/hot 绝不泄露本地个人搜索历史（如 AnyMart）
	for range 5 {
		_ = st.RecordSearch("AnyMart", 20)
	}
	hotReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/search/hot?window=all&limit=6", nil)
	hotRec := httptest.NewRecorder()
	srv.ServeHTTP(hotRec, hotReq)
	if hotRec.Code != http.StatusOK || strings.Contains(hotRec.Body.String(), "AnyMart") {
		t.Fatalf("expected /api/v1/search/hot 200 without local search history 'AnyMart', got %d: %s", hotRec.Code, hotRec.Body.String())
	}

	// 1. 跨站 Origin 必须返回 403
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/library/wishes", strings.NewReader(`{"title":"控方证人"}`))
	req.Header.Set("Origin", "https://evil.example.com")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site Origin, got %d", rec.Code)
	}

	// 2. 手机局域网同源 Origin (Origin == Host) 必须放行 200 (修复旧版局域网 403 回归!)
	req = httptest.NewRequest(http.MethodPost, "http://192.168.1.50:8787/api/v1/library/wishes", strings.NewReader(`{"title":"控方证人","note":"比利怀尔德"}`))
	req.Host = "192.168.1.50:8787"
	req.Header.Set("Origin", "http://192.168.1.50:8787")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for LAN same-origin write, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. text/plain 表单 CSRF 必须返回 415
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/library/wishes", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain write, got %d", rec.Code)
	}

	// 4. %2e%2e 路径穿越必须返回 400
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/media/douban/movie/%2e%2e", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for %%2e%%2e traversal, got %d", rec.Code)
	}

	// 5. 未传 keyword 且未传 all=true 时拒绝清空搜索历史
	req = httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:8787/api/v1/library/history", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty history delete, got %d", rec.Code)
	}

	// 6. 空 JSON 备份导入 (replace=true) 必须被拦截 400，保护已建求片记录
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/settings/restore?replace=true", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty restore JSON, got %d", rec.Code)
	}

	// 7. Gzip 响应与数据完整性校验
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/library/wishes", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip 200 response, got %d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	raw, _ := io.ReadAll(zr)
	_ = zr.Close()
	var parsed struct {
		Items []store.WishItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Items) != 1 || parsed.Items[0].Title != "控方证人" {
		t.Fatalf("unexpected wishes payload: %s", string(raw))
	}

	// 8. SPA 路由返回 HTML
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/discovery?main=movie_underrated", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `lang="zh-CN"`) {
		t.Fatalf("expected zh-CN SPA HTML, got %d: %s", rec.Code, rec.Body.String())
	}

	// 9. 记录看过 + 观影日期持久化 + /api/v1/library/stats 统计接口 + /me SPA 入口
	watchPayload := `{
		"media_id": "1889243",
		"source": "douban",
		"media_type": "movie",
		"title": "星际穿越",
		"year": "2014",
		"rating": 9.4,
		"status": "watched",
		"watched_at": "2026-12-15",
		"personal_rating": 5,
		"genres": ["科幻", "剧情"],
		"regions": ["美国"],
		"note": "非常经典"
	}`
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/library/watchlist", strings.NewReader(watchPayload))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for watchlist upsert, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/library/stats?year=2026", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/v1/library/stats, got %d: %s", rec.Code, rec.Body.String())
	}
	var stats store.WatchStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("unmarshal stats: %v", err)
	}
	if stats.TotalWatched != 1 || stats.PeriodWatched != 1 || stats.MovieWatched != 1 || stats.AvgPersonalRating != 5 {
		t.Fatalf("unexpected stats response: %+v", stats)
	}
	if len(stats.Timeline) != 1 || stats.Timeline[0].WatchedAt != "2026-12-15" || stats.Timeline[0].Title != "星际穿越" {
		t.Fatalf("unexpected stats timeline: %+v", stats.Timeline)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/me", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `lang="zh-CN"`) {
		t.Fatalf("expected zh-CN SPA HTML for /me, got %d", rec.Code)
	}

	// 10. 品牌图标与 PWA Manifest 静态资源 MIME 校验
	for _, asset := range []struct {
		path string
		mime string
	}{
		{"/favicon.svg", "image/svg+xml"},
		{"/apple-touch-icon.png", "image/png"},
		{"/icon-512.png", "image/png"},
		{"/manifest.webmanifest", "application/manifest+json"},
	} {
		req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+asset.path, nil)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), asset.mime) {
			t.Fatalf("expected 200 %s for %s, got %d content-type=%q", asset.mime, asset.path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}
