package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1518830942/reelpan"
	"github.com/1518830942/reelpan/internal/checker"
	"github.com/1518830942/reelpan/internal/config"
	"github.com/1518830942/reelpan/internal/engine"
	"github.com/1518830942/reelpan/internal/imgproxy"
	"github.com/1518830942/reelpan/internal/media"
	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

type Dependencies struct {
	Config          config.Config
	Store           *store.Store
	Router          *netrouter.Router
	Media           *media.Service
	Engine          *engine.Engine
	Checker         *checker.Checker
	ImgProxy        *imgproxy.Proxy
	BuiltinPSActive bool
}

type Server struct {
	deps   Dependencies
	mux    *http.ServeMux
	webFS  fs.FS
	gzPool sync.Pool
}

func New(deps Dependencies) (*Server, error) {
	s := &Server{
		deps: deps,
		mux:  http.NewServeMux(),
		gzPool: sync.Pool{
			New: func() any {
				w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
				return w
			},
		},
	}

	if deps.Config.WebDistDir != "" {
		if st, err := os.Stat(filepath.Join(deps.Config.WebDistDir, "index.html")); err == nil && !st.IsDir() {
			s.webFS = os.DirFS(deps.Config.WebDistDir)
		}
	}
	if s.webFS == nil {
		if sub, err := fs.Sub(reelpan.WebDistFS, "web/dist"); err == nil {
			s.webFS = sub
		}
	}

	s.registerRoutes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	// 跨站写操作防护（放行本机与手机局域网/反代同源访问，拦截恶意跨站请求）
	if isMutatingMethod(r.Method) && strings.HasPrefix(r.URL.Path, "/api/") {
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			writeError(w, http.StatusForbidden, "已拦截跨站写操作请求")
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != "null" {
			if !isSameOriginHost(origin, r.Host) {
				writeError(w, http.StatusForbidden, "请求来源与当前服务地址不一致，已拒绝跨站操作")
				return
			}
		} else if origin == "null" {
			writeError(w, http.StatusForbidden, "已拒绝匿名沙箱来源的写操作")
			return
		}
		if r.ContentLength > 0 {
			ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
			if !strings.HasPrefix(ct, "application/json") {
				writeError(w, http.StatusUnsupportedMediaType, "接口仅接受 application/json 请求体")
				return
			}
		}
	}

	// SSE 流与已压缩图床响应不套 Gzip
	if r.URL.Path == "/api/v1/search/stream" || r.URL.Path == "/api/v1/image-proxy" || !acceptsGzip(r) {
		s.mux.ServeHTTP(w, r)
		return
	}

	gz := s.gzPool.Get().(*gzip.Writer)
	defer s.gzPool.Put(gz)

	gw := &gzipResponseWriter{
		ResponseWriter: w,
		gz:             gz,
	}
	defer gw.Close()

	s.mux.ServeHTTP(gw, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/search/suggest", s.handleSuggest)
	s.mux.HandleFunc("GET /api/v1/search/hot", s.handleHot)

	s.mux.HandleFunc("GET /api/v1/discovery/catalog", s.handleDiscoveryCatalog)
	s.mux.HandleFunc("GET /api/v1/discovery/items", s.handleDiscoveryItems)
	s.mux.HandleFunc("GET /api/v1/media/{source}/{type}/{id}", s.handleMediaDetail)

	s.mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	s.mux.HandleFunc("GET /api/v1/search/stream", s.handleSearchStream)

	s.mux.HandleFunc("GET /api/v1/resources/{id}", s.handleResourceDetail)
	s.mux.HandleFunc("GET /api/v1/resources/{id}/files", s.handleResourceFiles)
	s.mux.HandleFunc("POST /api/v1/resources/check", s.handleResourcesCheck)

	s.mux.HandleFunc("GET /api/v1/library/stats", s.handleLibraryStats)
	s.mux.HandleFunc("GET /api/v1/library/watchlist", s.handleListWatchlist)
	s.mux.HandleFunc("POST /api/v1/library/watchlist", s.handleUpsertWatchlist)
	s.mux.HandleFunc("DELETE /api/v1/library/watchlist", s.handleDeleteWatchlist)

	s.mux.HandleFunc("GET /api/v1/library/saved", s.handleListSaved)
	s.mux.HandleFunc("POST /api/v1/library/saved", s.handleSaveResource)
	s.mux.HandleFunc("DELETE /api/v1/library/saved/{id}", s.handleDeleteSaved)

	s.mux.HandleFunc("GET /api/v1/library/history", s.handleListHistory)
	s.mux.HandleFunc("DELETE /api/v1/library/history", s.handleDeleteHistory)

	s.mux.HandleFunc("GET /api/v1/library/wishes", s.handleListWishes)
	s.mux.HandleFunc("POST /api/v1/library/wishes", s.handleCreateWish)
	s.mux.HandleFunc("PATCH /api/v1/library/wishes/{id}", s.handleUpdateWish)
	s.mux.HandleFunc("DELETE /api/v1/library/wishes/{id}", s.handleDeleteWish)

	s.mux.HandleFunc("GET /api/v1/settings", s.handleGetSettings)
	s.mux.HandleFunc("PUT /api/v1/settings", s.handleUpdateSettings)
	s.mux.HandleFunc("POST /api/v1/settings/diagnose", s.handleDiagnose)
	s.mux.HandleFunc("POST /api/v1/settings/test-channel", s.handleTestChannel)
	s.mux.HandleFunc("POST /api/v1/settings/clear-cache", s.handleClearCache)
	s.mux.HandleFunc("GET /api/v1/settings/backup", s.handleExportBackup)
	s.mux.HandleFunc("POST /api/v1/settings/restore", s.handleRestoreBackup)

	if s.deps.ImgProxy != nil {
		s.mux.Handle("GET /api/v1/image-proxy", s.deps.ImgProxy)
	}

	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "数据库暂不可用")
		return
	}
	eff, src := s.deps.Router.EffectiveProxy()
	cfg := s.deps.Store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"version":         config.AppVersion,
		"builtin_engine":  s.deps.BuiltinPSActive && cfg.BuiltinEngineEnabled,
		"effective_proxy": netrouter.RedactProxyURL(eff),
		"proxy_source":    src,
	})
}

func (s *Server) handleSuggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := parseInt(r.URL.Query().Get("limit"), 10, 1, 20)
	items, err := s.deps.Media.Suggest(r.Context(), q, limit)
	if err != nil {
		items = []media.SuggestItem{}
	}
	if items == nil {
		items = []media.SuggestItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleHot(w http.ResponseWriter, r *http.Request) {
	window := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("window")))
	switch window {
	case "popular", "hot", "all":
		window = "popular"
	default:
		window = "realtime"
	}
	limit := parseInt(r.URL.Query().Get("limit"), 12, 1, 24)

	var items []media.TrendingItem
	if s.deps.Media != nil {
		items = s.deps.Media.NetworkTrending(r.Context(), window, limit)
	}
	if items == nil {
		items = []media.TrendingItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"window": window,
		"items":  items,
	})
}

func (s *Server) handleDiscoveryCatalog(w http.ResponseWriter, _ *http.Request) {
	cfg := s.deps.Store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"categories":           s.deps.Media.Catalog(),
		"default_hide_unrated": cfg.DefaultHideUnrated,
	})
}

func (s *Server) handleDiscoveryItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cfg := s.deps.Store.GetSettings()
	hideUnrated := cfg.DefaultHideUnrated
	if raw := strings.TrimSpace(q.Get("hide_unrated")); raw != "" {
		hideUnrated = parseBool(raw)
	}
	page, err := s.deps.Media.Discover(r.Context(), media.DiscoverParams{
		Main:        q.Get("main"),
		Tag:         q.Get("tag"),
		Genre:       q.Get("genre"),
		Region:      q.Get("region"),
		Year:        q.Get("year"),
		Sort:        q.Get("sort"),
		Start:       parseInt(q.Get("start"), 0, 0, 5000),
		Limit:       parseInt(q.Get("limit"), 24, 1, 50),
		HideUnrated: hideUnrated,
		Refresh:     parseBool(q.Get("refresh")),
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, media.ErrUnsupportedCategory) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	if page.Items == nil {
		page.Items = []media.MediaCard{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleMediaDetail(w http.ResponseWriter, r *http.Request) {
	source := r.PathValue("source")
	mType := r.PathValue("type")
	id := r.PathValue("id")
	// 原始转义路径二次校验，拦截 %2e%2e 等编码穿越
	if strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2e") || strings.Contains(id, "..") {
		writeError(w, http.StatusBadRequest, "非法的影视条目编号")
		return
	}
	detail, err := s.deps.Media.GetDetail(r.Context(), source, mType, id)
	if err != nil {
		if errors.Is(err, media.ErrInvalidMediaID) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "未找到该影视条目")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kw := strings.TrimSpace(q.Get("keyword"))
	if kw == "" {
		writeError(w, http.StatusBadRequest, "请输入要搜索的影视名称")
		return
	}
	if len([]rune(kw)) > 120 {
		writeError(w, http.StatusBadRequest, "搜索词长度不能超过 120 个字符")
		return
	}
	aliases := splitCSV(q.Get("aliases"))
	drive := strings.ToLower(strings.TrimSpace(q.Get("drive")))
	refresh := parseBool(q.Get("refresh"))

	items, stats, err := s.deps.Engine.Search(r.Context(), engine.SearchParams{
		Keyword:     kw,
		Aliases:     aliases,
		DriveFilter: drive,
		Refresh:     refresh,
	}, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if drive != "" && drive != "all" {
		filtered := make([]store.Resource, 0, len(items))
		for _, it := range items {
			if it.DriveType == drive {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	if items == nil {
		items = []store.Resource{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keyword": kw,
		"items":   items,
		"stats":   stats,
	})
}

func (s *Server) handleSearchStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "当前连接不支持流式传输")
		return
	}
	q := r.URL.Query()
	kw := strings.TrimSpace(q.Get("keyword"))
	if kw == "" || len([]rune(kw)) > 120 {
		writeError(w, http.StatusBadRequest, "搜索关键词不能为空且不超过 120 字")
		return
	}
	aliases := splitCSV(q.Get("aliases"))
	refresh := parseBool(q.Get("refresh"))

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	var writeMu sync.Mutex
	sendSSE := func(ev engine.StreamEvent) {
		raw, err := json.Marshal(ev)
		if err != nil {
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if r.Context().Err() != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
		flusher.Flush()
	}

	doneCh := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-r.Context().Done():
				return
			case <-ticker.C:
				writeMu.Lock()
				if r.Context().Err() == nil {
					_, _ = io.WriteString(w, ": ping\n\n")
					flusher.Flush()
				}
				writeMu.Unlock()
			}
		}
	}()

	_, _, err := s.deps.Engine.Search(r.Context(), engine.SearchParams{
		Keyword: kw,
		Aliases: aliases,
		Refresh: refresh,
	}, sendSSE)
	close(doneCh)
	if err != nil && r.Context().Err() == nil {
		sendSSE(engine.StreamEvent{Type: "error", Message: err.Error()})
	}
}

func (s *Server) handleResourceDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	res, err := s.deps.Store.GetResource(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询资源详情失败")
		return
	}
	if res == nil {
		writeError(w, http.StatusNotFound, "未找到该资源，可能已被清理，请返回重新搜索")
		return
	}
	s.deps.Store.IncrementResourceClick(id)
	res.Clicks++

	savedInfo, _ := s.deps.Store.GetSavedResource(id)
	var relKeywords []string
	if ctxKw := strings.TrimSpace(r.URL.Query().Get("keyword")); ctxKw != "" {
		relKeywords = append(relKeywords, ctxKw)
	}
	if titleToken := extractTitleLead(res.Title); titleToken != "" {
		relKeywords = append(relKeywords, titleToken)
	}
	related, _ := s.deps.Store.SearchLocalResources(relKeywords, id, 8)
	if related == nil {
		related = []store.Resource{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":   res,
		"saved_info": savedInfo,
		"related":    related,
	})
}

func extractTitleLead(title string) string {
	clean := strings.TrimSpace(title)
	for _, sep := range []string{"(", "（", "【", "[", " ", "."} {
		if idx := strings.Index(clean, sep); idx > 0 {
			cand := strings.TrimSpace(clean[:idx])
			if len([]rune(cand)) >= 2 {
				clean = cand
				break
			}
		}
	}
	runes := []rune(clean)
	if len(runes) > 12 {
		return string(runes[:12])
	}
	return clean
}

func (s *Server) handleResourceFiles(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	pass := strings.TrimSpace(r.URL.Query().Get("passcode"))
	refresh := parseBool(r.URL.Query().Get("refresh"))

	res, err := s.deps.Store.GetResource(id)
	if err != nil || res == nil {
		writeError(w, http.StatusNotFound, "未找到该资源")
		return
	}
	if !refresh && pass == "" && len(res.FileTree) > 2 {
		var cachedNodes []store.FileNode
		if json.Unmarshal(res.FileTree, &cachedNodes) == nil && len(cachedNodes) > 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"supported": true,
				"message":   "已加载缓存目录结构",
				"files":     cachedNodes,
			})
			return
		}
	}

	nodes, msg, supported, err := s.deps.Checker.FetchFileTree(r.Context(), id, pass)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"supported": supported,
			"message":   msg,
			"files":     []store.FileNode{},
		})
		return
	}
	if nodes == nil {
		nodes = []store.FileNode{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"supported": supported,
		"message":   msg,
		"files":     nodes,
	})
}

func (s *Server) handleResourcesCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs      []string `json:"ids"`
		Passcode string   `json:"passcode"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 30 {
		writeError(w, http.StatusBadRequest, "单次检测资源数量需在 1 到 30 条之间")
		return
	}
	results, err := s.deps.Checker.CheckResources(r.Context(), body.IDs, body.Passcode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []checker.CheckOutcome{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// --- 片单、观影统计、收藏、历史与求片 ---

func (s *Server) handleLibraryStats(w http.ResponseWriter, r *http.Request) {
	year := strings.TrimSpace(r.URL.Query().Get("year"))
	stats, err := s.deps.Store.GetWatchStats(year)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "计算观影统计失败")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleListWatchlist(w http.ResponseWriter, r *http.Request) {
	items, err := s.deps.Store.ListWatchlist(strings.TrimSpace(r.URL.Query().Get("status")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取片单失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleUpsertWatchlist(w http.ResponseWriter, r *http.Request) {
	var item store.WatchlistItem
	if err := decodeJSON(w, r, 64<<10, &item); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.deps.Store.UpsertWatchlist(item)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": saved})
}

func (s *Server) handleDeleteWatchlist(w http.ResponseWriter, r *http.Request) {
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	mediaID := strings.TrimSpace(r.URL.Query().Get("media_id"))
	if mediaID == "" {
		writeError(w, http.StatusBadRequest, "缺少 media_id 参数")
		return
	}
	if err := s.deps.Store.DeleteWatchlist(source, mediaID); err != nil {
		writeError(w, http.StatusInternalServerError, "移出片单失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListSaved(w http.ResponseWriter, _ *http.Request) {
	items, err := s.deps.Store.ListSavedResources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取收藏资源失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleSaveResource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ResourceID string   `json:"resource_id"`
		Tags       []string `json:"tags"`
		Note       string   `json:"note"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.deps.Store.SaveResource(body.ResourceID, body.Tags, body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleDeleteSaved(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.deps.Store.RemoveSavedResource(id); err != nil {
		writeError(w, http.StatusInternalServerError, "取消收藏失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListHistory(w http.ResponseWriter, r *http.Request) {
	limit := parseInt(r.URL.Query().Get("limit"), 30, 1, 100)
	items, err := s.deps.Store.ListSearchHistory(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取搜索历史失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clearAll := parseBool(q.Get("all"))
	kw := strings.TrimSpace(q.Get("keyword"))
	if !clearAll && kw == "" {
		writeError(w, http.StatusBadRequest, "请指定要删除的搜索词或显式传入 all=true")
		return
	}
	if err := s.deps.Store.DeleteSearchHistory(kw, clearAll); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListWishes(w http.ResponseWriter, _ *http.Request) {
	items, err := s.deps.Store.ListWishes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取求片清单失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateWish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
		Note  string `json:"note"`
	}
	if err := decodeJSON(w, r, 32<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.deps.Store.CreateWish(body.Title, body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleUpdateWish(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "无效的记录编号")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, 16<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.deps.Store.UpdateWishStatus(id, body.Status); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteWish(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "无效的记录编号")
		return
	}
	if err := s.deps.Store.DeleteWish(id); err != nil {
		writeError(w, http.StatusInternalServerError, "删除记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- 设置、诊断与备份 ---

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	cfg := s.deps.Store.GetSettings()
	eff, src := s.deps.Router.EffectiveProxy()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":        cfg,
		"effective_proxy": netrouter.RedactProxyURL(eff),
		"proxy_source":    src,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var cfg store.AppSettings
	if err := decodeJSON(w, r, 128<<10, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	normProxy, err := netrouter.NormalizeProxyURL(cfg.ProxyURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg.ProxyURL = normProxy

	if cfg.ExternalPanSou.Enabled || cfg.ExternalPanSou.BaseURL != "" {
		if err := validateExternalEndpoint(cfg.ExternalPanSou.BaseURL, true); err != nil {
			writeError(w, http.StatusBadRequest, "外部聚合源地址无效："+err.Error())
			return
		}
	}
	if cfg.CustomWebhook.Enabled || cfg.CustomWebhook.URLTemplate != "" {
		probe := strings.ReplaceAll(cfg.CustomWebhook.URLTemplate, "{keyword}", "test")
		if err := validateExternalEndpoint(probe, true); err != nil {
			writeError(w, http.StatusBadRequest, "自定义接口模板无效："+err.Error())
			return
		}
	}

	if err := s.deps.Router.SetConfiguredProxy(cfg.ProxyURL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.deps.Store.SaveSettings(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	saved := s.deps.Store.GetSettings()
	eff, src := s.deps.Router.EffectiveProxy()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":        saved,
		"effective_proxy": netrouter.RedactProxyURL(eff),
		"proxy_source":    src,
	})
}

func validateExternalEndpoint(raw string, allowLoopback bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("地址不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return errors.New("URL 格式错误")
	}
	sc := strings.ToLower(u.Scheme)
	if sc != "http" && sc != "https" {
		return errors.New("仅支持 http 或 https")
	}
	host := strings.ToLower(u.Hostname())
	if allowLoopback && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if netrouter.IsBlockedNonPublicAddr(ip) {
			return errors.New("禁止指向云元数据或内网保留地址")
		}
		return nil
	}
	_, err = netrouter.ValidatePublicHTTPURL(trimmed)
	return err
}

func (s *Server) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProxyURL *string `json:"proxy_url"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, 16<<10, &body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	report, err := s.deps.Router.Diagnose(r.Context(), body.ProxyURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ChannelID string  `json:"channel_id"`
		ProxyURL  *string `json:"proxy_url"`
	}
	if err := decodeJSON(w, r, 16<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.deps.Engine.TestTelegramChannel(r.Context(), body.ChannelID, body.ProxyURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleClearCache(w http.ResponseWriter, _ *http.Request) {
	if err := s.deps.Store.ClearAllCache(); err != nil {
		writeError(w, http.StatusInternalServerError, "清理缓存失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleExportBackup(w http.ResponseWriter, _ *http.Request) {
	bundle, err := s.deps.Store.ExportBackup()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成备份失败")
		return
	}
	filename := fmt.Sprintf("reelpan-backup-%s.json", time.Now().Format("20060102"))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	replace := parseBool(r.URL.Query().Get("replace"))
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取备份文件失败或文件超过 10MB 上限")
		return
	}
	counts, err := s.deps.Store.ImportBackup(raw, replace)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"imported": counts,
	})
}

// --- 内嵌 SPA 静态资源托管 ---

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "接口路径不存在")
		return
	}
	if s.webFS == nil {
		s.serveFallbackHTML(w)
		return
	}

	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleanPath != "" && cleanPath != "." {
		if f, err := s.webFS.Open(cleanPath); err == nil {
			defer f.Close()
			if st, err := f.Stat(); err == nil && !st.IsDir() {
				if strings.HasPrefix(cleanPath, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "public, max-age=3600")
				}
				if strings.HasSuffix(cleanPath, ".webmanifest") {
					w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
				} else if strings.HasSuffix(cleanPath, ".svg") {
					w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
				}
				if rs, ok := f.(io.ReadSeeker); ok {
					http.ServeContent(w, r, st.Name(), st.ModTime(), rs)
					return
				}
				data, _ := io.ReadAll(f)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
		} else if strings.HasPrefix(cleanPath, "assets/") {
			http.NotFound(w, r)
			return
		}
	}

	idxFile, err := s.webFS.Open("index.html")
	if err != nil {
		s.serveFallbackHTML(w)
		return
	}
	defer idxFile.Close()
	data, err := io.ReadAll(idxFile)
	if err != nil {
		s.serveFallbackHTML(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) serveFallbackHTML(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>影盘 ReelPan</title></head><body><h1>影盘 ReelPan</h1><p>服务已就绪。</p></body></html>`)
}

// --- HTTP 工具助手 ---

func isMutatingMethod(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch || m == http.MethodDelete
}

func isSameOriginHost(originRaw, reqHost string) bool {
	u, err := url.Parse(originRaw)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	oh, op := splitHostDefaultPort(u.Host, u.Scheme)
	rh, rp := splitHostDefaultPort(reqHost, u.Scheme)
	return strings.EqualFold(oh, rh) && op == rp
}

func splitHostDefaultPort(hostport, scheme string) (string, string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return h, p
	}
	defPort := "80"
	if strings.EqualFold(scheme, "https") {
		defPort = "443"
	}
	return strings.Trim(hostport, "[]"), defPort
}

func decodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return errors.New("请求 JSON 格式无效：" + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{
		"ok":      false,
		"message": message,
		"error":   message,
	})
}

func parseInt(raw string, def, minVal, maxVal int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func parseBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.TrimSpace(strings.SplitN(part, ";", 2)[0]) == "gzip" {
			return true
		}
	}
	return false
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	enabled     bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified || code < 200 || g.Header().Get("Content-Encoding") != "" {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	g.enabled = true
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.gz.Reset(g.ResponseWriter)
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.enabled {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if g.enabled {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Close() {
	if g.enabled {
		_ = g.gz.Close()
		g.enabled = false
	}
}

func StartContext(baseCtx context.Context, addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		BaseContext: func(_ net.Listener) context.Context {
			return baseCtx
		},
	}
}
