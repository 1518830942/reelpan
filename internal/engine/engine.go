package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	psconfig "pansou/config"
	psplugin "pansou/plugin"
	_ "pansou/registry"
	psservice "pansou/service"
	psutil "pansou/util"
	pscache "pansou/util/cache"

	"github.com/1518830942/reelpan/internal/config"
	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

const searchCacheTTL = 15 * time.Minute

type SearchParams struct {
	Keyword     string
	Aliases     []string
	DriveFilter string
	Refresh     bool
}

type SearchStats struct {
	Total        int            `json:"total"`
	PrimaryCount int            `json:"primary_count"`
	MentionCount int            `json:"mention_count"`
	DriveCounts  map[string]int `json:"drive_counts"`
	SourcesDone  int            `json:"sources_done"`
	SourcesTotal int            `json:"sources_total"`
	Cached       bool           `json:"cached"`
	ElapsedMS    int64          `json:"elapsed_ms"`
	Warnings     []string       `json:"warnings,omitempty"`
}

type StreamEvent struct {
	Type    string           `json:"type"` // "items" | "progress" | "done" | "error"
	Items   []store.Resource `json:"items,omitempty"`
	Stats   SearchStats      `json:"stats"`
	Message string           `json:"message,omitempty"`
}

type Options struct {
	DataDir              string
	EnableEmbeddedPanSou bool
	AliasResolver        func(ctx context.Context, keyword string) []string
}

var (
	embeddedPSOnce   sync.Once
	sharedPSService  *psservice.SearchService
	sharedProxyRoute atomic.Value // *netrouter.Router
)

type Engine struct {
	store      *store.Store
	router     *netrouter.Router
	opts       Options
	psService  *psservice.SearchService
	tgBaseURL  string
	httpClient *http.Client // 仅用于隔离单测覆盖，生产环境为 nil（走 router.SplitClient()）
}

func New(st *store.Store, router *netrouter.Router, opts Options) (*Engine, error) {
	if st == nil {
		return nil, errors.New("store 不能为空")
	}
	if router == nil {
		router = netrouter.NewRouter("")
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = config.ResolveDefaultDataDir()
	}

	eng := &Engine{
		store:     st,
		router:    router,
		opts:      opts,
		tgBaseURL: "https://t.me/s",
	}

	if opts.EnableEmbeddedPanSou {
		sharedProxyRoute.Store(router)
		initEmbeddedPanSou(opts.DataDir)
		eng.psService = sharedPSService
	}

	return eng, nil
}

func initEmbeddedPanSou(dataDir string) {
	embeddedPSOnce.Do(func() {
		cachePath := filepath.Join(dataDir, "pansou-cache")
		_ = os.MkdirAll(cachePath, 0o755)
		// 部分内置插件 (qqpd/weibo/panlian/woniu) 的 Initialize 直接读取 CACHE_PATH 环境变量，
		// 显式锚定至 cachePath 可彻底杜绝裸跑或测试时在当前工作目录下生成散落 ./cache 文件夹。
		if strings.TrimSpace(os.Getenv("CACHE_PATH")) == "" {
			_ = os.Setenv("CACHE_PATH", cachePath)
		}

		// 1. 注入动态网络分流代理：国内插件强制直连 (Proxy: nil)，海外 TG / CF 站点动态跟随当前生效代理
		psutil.SetCustomProxyFunc(func(req *http.Request) (*url.URL, error) {
			if v := sharedProxyRoute.Load(); v != nil {
				if r, ok := v.(*netrouter.Router); ok && r != nil {
					return r.ProxyForRequest(req)
				}
			}
			return nil, nil
		})

		// 2. 注入内置 PanSou 运行时配置，不依赖任何外部环境变量
		psconfig.AppConfig = &psconfig.Config{
			CacheEnabled:                true,
			CachePath:                   cachePath,
			CacheMaxSizeMB:              200,
			CacheTTLMinutes:             60,
			DefaultChannels:             config.BuiltinPanSouChannels,
			DefaultConcurrency:          48,
			PluginTimeout:               8 * time.Second,
			AsyncPluginEnabled:          true,
			EnabledPlugins:              config.CuratedPanSouPlugins,
			AsyncResponseTimeout:        6,
			AsyncResponseTimeoutDur:     6 * time.Second,
			AsyncMaxBackgroundWorkers:   24,
			AsyncMaxBackgroundTasks:     120,
			AsyncCacheTTLHours:          6,
			AsyncLogEnabled:             false,
			PluginSearchDetailLog:       false,
			UpstreamIdleConnTimeout:     90 * time.Second,
			UpstreamMaxIdleConnsPerHost: 20,
			TGChannelTimeout:            6 * time.Second,
			TGChannelRequestTimeout:     5 * time.Second,
			TGResponseMaxBytes:          4 << 20,
			PluginBatchTimeout:          6 * time.Second,
			OutboundMaxConcurrency:      64,
			PluginSJFEnabled:            true,
			PluginBackfillEnabled:       true,
		}

		// 3. 初始化共享连接池、异步缓存批量写入器、异步插件池与精选影视插件集
		psutil.InitHTTPClient()
		if cwMgr, err := pscache.NewDelayedBatchWriteManager(); err == nil && cwMgr != nil {
			_ = cwMgr.Initialize()
			psservice.SetGlobalCacheWriteManager(cwMgr)
		}
		psplugin.InitAsyncPluginSystem()

		pm := psplugin.NewPluginManager()
		pm.RegisterGlobalPluginsWithFilter(config.CuratedPanSouPlugins)
		sharedPSService = psservice.NewSearchService(pm)
	})
}

func (e *Engine) Close() error {
	return nil
}

func (e *Engine) clientForTG() *http.Client {
	if e.httpClient != nil {
		return e.httpClient
	}
	return e.router.SplitClient()
}

func (e *Engine) clientForExtension(isLoopback bool) *http.Client {
	if e.httpClient != nil {
		return e.httpClient
	}
	if isLoopback {
		return e.router.DirectClient()
	}
	return e.router.SplitClient()
}

// buildSearchCacheKey 使用长度前缀编码构造无碰撞缓存键（包含规范化 Keyword 与排序去重后的 Aliases）。
func buildSearchCacheKey(keyword string, aliases []string) string {
	normKW := normalizeCacheToken(keyword)
	seen := map[string]bool{normKW: true}
	cleanAliases := make([]string, 0, len(aliases))
	for _, a := range aliases {
		na := normalizeCacheToken(a)
		if na == "" || seen[na] {
			continue
		}
		seen[na] = true
		cleanAliases = append(cleanAliases, na)
	}
	sort.Strings(cleanAliases)

	var b strings.Builder
	b.Grow(64 + len(normKW) + len(cleanAliases)*16)
	b.WriteString("search:v1:kw=")
	b.WriteString(fmt.Sprintf("%d:%s", len(normKW), normKW))
	b.WriteString(fmt.Sprintf(";al=%d:", len(cleanAliases)))
	for _, a := range cleanAliases {
		b.WriteString(fmt.Sprintf("%d:%s;", len(a), a))
	}
	return b.String()
}

func normalizeCacheToken(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

// Search 执行三段渐进式 SSE 流式检索、脏链接清洗、跨镜像去重与影视优先相关性排序。
func (e *Engine) Search(ctx context.Context, p SearchParams, onEvent func(StreamEvent)) ([]store.Resource, SearchStats, error) {
	start := time.Now()
	kw := strings.TrimSpace(p.Keyword)
	rc := utf8.RuneCountInString(kw)
	if rc < 1 {
		return nil, SearchStats{DriveCounts: map[string]int{}}, errors.New("搜索关键词不能为空")
	}
	if rc > 120 {
		return nil, SearchStats{DriveCounts: map[string]int{}}, errors.New("搜索关键词长度不能超过 120 个字符")
	}

	var emitMu sync.Mutex
	emit := func(ev StreamEvent) {
		if onEvent == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		onEvent(ev)
	}

	driveFilter := normalizeDriveFilter(p.DriveFilter)

	// 合并调用方传入别名与可选动态别名解析器（如豆瓣外文原名 aka）
	allAliases := append([]string(nil), p.Aliases...)
	if e.opts.AliasResolver != nil {
		resCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		extra := e.opts.AliasResolver(resCtx, kw)
		cancel()
		if len(extra) > 0 {
			allAliases = append(allAliases, extra...)
		}
	}

	cacheKey := buildSearchCacheKey(kw, allAliases)
	plan := BuildQueryPlan(kw, allAliases)

	// 1. 尝试命中 15 分钟非空检索快照缓存
	if !p.Refresh {
		if raw, ok := e.store.GetCache(cacheKey); ok && len(raw) > 0 {
			var cached []store.Resource
			if err := json.Unmarshal(raw, &cached); err == nil && len(cached) > 0 {
				hydrated, err := e.store.UpsertResourcesBatch(cached)
				if err != nil || len(hydrated) == 0 {
					hydrated = cached
				}
				reScored := make([]store.Resource, 0, len(hydrated))
				for _, it := range hydrated {
					if sc, keep := ScoreAndClassifyResource(it, plan); keep {
						reScored = append(reScored, sc)
					}
				}
				if len(reScored) > 0 {
					SortResources(reScored, plan.AllowNonVideo)
					filtered, stats := summarizeAndFilter(reScored, driveFilter, 1, 1, true, start, nil)
					_ = e.store.RecordSearch(kw, len(reScored))
					emit(StreamEvent{Type: "items", Items: filtered, Stats: stats})
					emit(StreamEvent{Type: "done", Stats: stats})
					return filtered, stats, nil
				}
			}
		}
	}

	// 2. 组装实时并发源清单
	settings := e.store.GetSettings()
	enabledChannels := make([]store.TelegramChannel, 0, len(settings.TelegramChannels))
	for _, ch := range settings.TelegramChannels {
		if ch.Enabled && store.NormalizeChannelID(ch.ID) != "" {
			enabledChannels = append(enabledChannels, ch)
		}
	}

	var psQueries []string
	if settings.BuiltinEngineEnabled && e.psService != nil {
		psQueries = append(psQueries, kw)
		// 若存在关键续集/去冒号改写词或外文主别名，补查第 2 路以大幅提升命中率
		if len(plan.FetchQueries) > 1 && !strings.EqualFold(plan.FetchQueries[1], kw) {
			psQueries = append(psQueries, plan.FetchQueries[1])
		}
	}

	useExtPanSou := settings.ExternalPanSou.Enabled && strings.TrimSpace(settings.ExternalPanSou.BaseURL) != ""
	useWebhook := settings.CustomWebhook.Enabled && strings.TrimSpace(settings.CustomWebhook.URLTemplate) != ""

	sourcesTotal := len(enabledChannels) + len(psQueries)
	if useExtPanSou {
		sourcesTotal++
	}
	if useWebhook {
		sourcesTotal++
	}

	agg := newStreamAggregator(e.store, plan, driveFilter, sourcesTotal, start)

	// 3. Tier 0：本地已归档高相关资源 <15ms 首包秒推
	if localItems, err := e.store.SearchLocalResources(plan.FetchQueries, "", 24); err == nil && len(localItems) > 0 {
		tier0Candidates := make([]store.Resource, 0, len(localItems))
		for _, it := range localItems {
			if sc, keep := ScoreAndClassifyResource(it, plan); keep && sc.MatchLevel == "primary" {
				tier0Candidates = append(tier0Candidates, sc)
			}
		}
		if len(tier0Candidates) > 0 {
			delta, stats := agg.ingest(tier0Candidates, false)
			if len(delta) > 0 {
				emit(StreamEvent{Type: "items", Items: delta, Stats: stats})
			}
		}
	}

	var wg sync.WaitGroup
	var tgNetFailures int32

	// 4. Tier 1：公开 Telegram 频道并发流式首屏检索
	if len(enabledChannels) > 0 {
		conc := settings.SearchConcurrency
		if conc <= 0 {
			conc = 16
		}
		chTimeout := time.Duration(settings.ChannelTimeoutSec) * time.Second
		if chTimeout <= 0 {
			chTimeout = 8 * time.Second
		}
		sem := make(chan struct{}, conc)
		tgClient := e.clientForTG()

		for _, ch := range enabledChannels {
			ch := ch
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					_, st := agg.ingest(nil, true)
					emit(StreamEvent{Type: "progress", Stats: st})
					return
				}

				items, err := e.fetchTelegramChannel(ctx, tgClient, ch.ID, kw, chTimeout)
				if err != nil {
					atomic.AddInt32(&tgNetFailures, 1)
					_, st := agg.ingest(nil, true)
					emit(StreamEvent{Type: "progress", Stats: st})
					return
				}
				// 若主词在该频道 0 命中且有紧凑续集改写词（如 "沙丘 第二部" -> "沙丘2"），自动快速补查一次
				if len(items) == 0 && len(plan.FetchQueries) > 1 && ctx.Err() == nil {
					if extra, err2 := e.fetchTelegramChannel(ctx, tgClient, ch.ID, plan.FetchQueries[1], chTimeout); err2 == nil {
						items = extra
					}
				}

				delta, st := agg.ingest(items, true)
				if len(delta) > 0 {
					emit(StreamEvent{Type: "items", Items: delta, Stats: st})
				} else {
					emit(StreamEvent{Type: "progress", Stats: st})
				}
			}()
		}
	}

	// 5. Tier 2-A：进程内全量聚合引擎（80+ 精选频道 + 60+ 影视网盘站点插件）
	for _, pq := range psQueries {
		pq := pq
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ctx.Err() != nil {
				_, st := agg.ingest(nil, true)
				emit(StreamEvent{Type: "progress", Stats: st})
				return
			}
			resp, err := e.psService.Search(pq, config.BuiltinPanSouChannels, 0, p.Refresh, "all", "all", nil, nil, nil)
			if err != nil {
				agg.addWarning("部分内置聚合源请求超时，已返回可用结果")
				_, st := agg.ingest(nil, true)
				emit(StreamEvent{Type: "progress", Stats: st})
				return
			}
			converted := convertPanSouResponse(resp)
			delta, st := agg.ingest(converted, true)
			if len(delta) > 0 {
				emit(StreamEvent{Type: "items", Items: delta, Stats: st})
			} else {
				emit(StreamEvent{Type: "progress", Stats: st})
			}
		}()
	}

	// 6. Tier 2-B：可选外部扩展源与自定义 Webhook
	if useExtPanSou {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := e.fetchExternalPanSou(ctx, settings.ExternalPanSou.BaseURL, kw, p.Refresh)
			if err != nil {
				agg.addWarning("外部扩展搜索源连接失败，已自动跳过")
				_, st := agg.ingest(nil, true)
				emit(StreamEvent{Type: "progress", Stats: st})
				return
			}
			delta, st := agg.ingest(items, true)
			if len(delta) > 0 {
				emit(StreamEvent{Type: "items", Items: delta, Stats: st})
			} else {
				emit(StreamEvent{Type: "progress", Stats: st})
			}
		}()
	}

	if useWebhook {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := e.fetchCustomWebhook(ctx, settings.CustomWebhook, kw)
			if err != nil {
				agg.addWarning("自定义 Webhook 搜索源请求失败，已自动跳过")
				_, st := agg.ingest(nil, true)
				emit(StreamEvent{Type: "progress", Stats: st})
				return
			}
			delta, st := agg.ingest(items, true)
			if len(delta) > 0 {
				emit(StreamEvent{Type: "items", Items: delta, Stats: st})
			} else {
				emit(StreamEvent{Type: "progress", Stats: st})
			}
		}()
	}

	wg.Wait()

	if len(enabledChannels) > 0 && int(atomic.LoadInt32(&tgNetFailures)) == len(enabledChannels) && ctx.Err() == nil {
		agg.addWarning("公开 Telegram 频道连接超时，可在「设置」中检查本地代理端口状态")
	}

	allItems, warnings := agg.finalize()
	_ = e.store.RecordSearch(kw, len(allItems))

	// 硬规则：仅当存在非空有效结果且未取消时才写入 15 分钟缓存；断网或 0 结果绝不缓存！
	if len(allItems) > 0 && ctx.Err() == nil {
		if payload, err := json.Marshal(allItems); err == nil {
			_ = e.store.SetCache(cacheKey, payload, searchCacheTTL)
		}
	}

	finalFiltered, finalStats := summarizeAndFilter(allItems, driveFilter, sourcesTotal, sourcesTotal, false, start, warnings)
	emit(StreamEvent{Type: "done", Stats: finalStats})
	return finalFiltered, finalStats, nil
}

// TestTelegramChannel 探测单个公开 Telegram 频道连通性，支持传入未保存的草稿代理地址即时测试。
func (e *Engine) TestTelegramChannel(ctx context.Context, channelID string, draftProxy *string) (netrouter.RouteProbeResult, error) {
	trimmedRaw := strings.TrimSpace(channelID)
	if trimmedRaw == "" || strings.ContainsAny(trimmedRaw, " \t\r\n") {
		return netrouter.RouteProbeResult{}, errors.New("频道格式无效，请输入如 @tgsearchers7 或 https://t.me/s/tgsearchers7")
	}
	cleanID := store.NormalizeChannelID(trimmedRaw)
	if cleanID == "" {
		return netrouter.RouteProbeResult{}, errors.New("频道格式无效，请输入如 @tgsearchers7 或 https://t.me/s/tgsearchers7")
	}

	base := strings.TrimRight(e.tgBaseURL, "/")
	targetURL := base + "/" + url.PathEscape(cleanID)

	client := e.clientForTG()
	effProxy, _ := e.router.EffectiveProxy()
	routeMode := "海外代理转发"
	if effProxy == "" {
		routeMode = "直连回退（未检出本地代理）"
	}

	var tempTransport *http.Transport
	if draftProxy != nil && e.httpClient == nil {
		trimmed := strings.TrimSpace(*draftProxy)
		if trimmed != "" {
			norm, err := netrouter.NormalizeProxyURL(trimmed)
			if err != nil {
				return netrouter.RouteProbeResult{}, err
			}
			parsed, _ := url.Parse(norm)
			effProxy = norm
			routeMode = "未保存草稿代理测试"
			tempTransport = &http.Transport{
				Proxy:               http.ProxyURL(parsed),
				ForceAttemptHTTP2:   true,
				TLSHandshakeTimeout: 6 * time.Second,
			}
			client = &http.Client{Transport: tempTransport, Timeout: 8 * time.Second}
		} else {
			effProxy, _ = netrouter.DetectAutoProxy()
			if effProxy != "" {
				parsed, _ := url.Parse(effProxy)
				routeMode = "系统自动代理测试"
				tempTransport = &http.Transport{
					Proxy:               http.ProxyURL(parsed),
					ForceAttemptHTTP2:   true,
					TLSHandshakeTimeout: 6 * time.Second,
				}
				client = &http.Client{Transport: tempTransport, Timeout: 8 * time.Second}
			} else {
				routeMode = "直连回退（未检出本地代理）"
				client = e.router.PublicDirectClient()
			}
		}
	}
	if tempTransport != nil {
		defer tempTransport.CloseIdleConnections()
	}

	pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	reqStart := time.Now()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return netrouter.RouteProbeResult{
			Name:      "@" + cleanID,
			Target:    targetURL,
			RouteMode: routeMode,
			ProxyUsed: netrouter.RedactProxyURL(effProxy),
			Message:   "构造请求失败",
		}, nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")

	resp, err := client.Do(req)
	latency := time.Since(reqStart).Milliseconds()
	if err != nil {
		return netrouter.RouteProbeResult{
			Name:      "@" + cleanID,
			Target:    targetURL,
			RouteMode: routeMode,
			ProxyUsed: netrouter.RedactProxyURL(effProxy),
			LatencyMS: latency,
			OK:        false,
			Message:   humanizeProbeErr(err),
		}, nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	htmlStr := string(body)

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return netrouter.RouteProbeResult{
			Name:       "@" + cleanID,
			Target:     targetURL,
			RouteMode:  routeMode,
			ProxyUsed:  netrouter.RedactProxyURL(effProxy),
			OK:         false,
			StatusCode: resp.StatusCode,
			LatencyMS:  latency,
			Message:    fmt.Sprintf("频道页面返回异常状态 (HTTP %d)", resp.StatusCode),
		}, nil
	}

	hasPreview := strings.Contains(htmlStr, "tgme_widget_message_wrap") ||
		strings.Contains(htmlStr, "tgme_channel_info") ||
		strings.Contains(htmlStr, "tme_no_messages_found")
	if !hasPreview {
		return netrouter.RouteProbeResult{
			Name:       "@" + cleanID,
			Target:     targetURL,
			RouteMode:  routeMode,
			ProxyUsed:  netrouter.RedactProxyURL(effProxy),
			OK:         false,
			StatusCode: resp.StatusCode,
			LatencyMS:  latency,
			Message:    "该频道不存在或未开启公开网页预览",
		}, nil
	}

	msgCount := strings.Count(htmlStr, "tgme_widget_message_wrap")
	msg := fmt.Sprintf("频道连通正常 (HTTP %d)", resp.StatusCode)
	if msgCount > 0 {
		msg = fmt.Sprintf("频道连通正常，预览页含 %d 条近期消息", msgCount)
	}
	return netrouter.RouteProbeResult{
		Name:       "@" + cleanID,
		Target:     targetURL,
		RouteMode:  routeMode,
		ProxyUsed:  netrouter.RedactProxyURL(effProxy),
		OK:         true,
		StatusCode: resp.StatusCode,
		LatencyMS:  latency,
		Message:    msg,
	}, nil
}

func humanizeProbeErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "context deadline exceeded") || strings.Contains(s, "Client.Timeout"):
		return "连接超时，请检查本地代理软件或网络连接"
	case strings.Contains(s, "connection refused"):
		return "代理端口拒绝连接，请确认代理已开启且端口一致"
	case strings.Contains(s, "no such host"):
		return "域名解析失败，请检查网络连接"
	default:
		return "连接失败：" + s
	}
}

// --- 并发流式去重聚合器 ---

type streamAggregator struct {
	mu           sync.Mutex
	st           *store.Store
	plan         *QueryPlan
	driveFilter  string
	byKey        map[string]store.Resource
	emittedFp    map[string]string
	sourcesDone  int
	sourcesTotal int
	start        time.Time
	warnings     []string
	warnSeen     map[string]bool
}

func newStreamAggregator(st *store.Store, plan *QueryPlan, driveFilter string, sourcesTotal int, start time.Time) *streamAggregator {
	return &streamAggregator{
		st:           st,
		plan:         plan,
		driveFilter:  driveFilter,
		byKey:        make(map[string]store.Resource, 64),
		emittedFp:    make(map[string]string, 64),
		sourcesTotal: sourcesTotal,
		start:        start,
		warnSeen:     make(map[string]bool),
	}
}

func (a *streamAggregator) addWarning(msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	a.mu.Lock()
	if !a.warnSeen[msg] {
		a.warnSeen[msg] = true
		a.warnings = append(a.warnings, msg)
	}
	a.mu.Unlock()
}

func (a *streamAggregator) ingest(candidates []store.Resource, markSourceDone bool) ([]store.Resource, SearchStats) {
	// 先在锁外对候选资源做相关性打分过滤
	valid := make([]store.Resource, 0, len(candidates))
	for _, c := range candidates {
		if c.CanonicalKey == "" || !store.IsSafeShareURL(c.ShareURL) {
			continue
		}
		if c.ID == "" {
			c.ID = store.ResourceIDFromCanonical(c.CanonicalKey)
		}
		if sc, keep := ScoreAndClassifyResource(c, a.plan); keep {
			valid = append(valid, sc)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if markSourceDone && a.sourcesDone < a.sourcesTotal {
		a.sourcesDone++
	}

	toPersist := make([]store.Resource, 0, len(valid))
	for _, item := range valid {
		if existing, ok := a.byKey[item.CanonicalKey]; ok {
			merged := MergeResource(existing, item)
			if sc, keep := ScoreAndClassifyResource(merged, a.plan); keep {
				a.byKey[item.CanonicalKey] = sc
				toPersist = append(toPersist, sc)
			}
		} else {
			a.byKey[item.CanonicalKey] = item
			toPersist = append(toPersist, item)
		}
	}

	// 批量持久化并回填已有的验链绿标、提取码与收藏状态
	if len(toPersist) > 0 {
		if saved, err := a.st.UpsertResourcesBatch(toPersist); err == nil {
			for _, sItem := range saved {
				if cur, ok := a.byKey[sItem.CanonicalKey]; ok {
					merged := MergeResource(cur, sItem)
					merged.Saved = sItem.Saved
					merged.Clicks = sItem.Clicks
					if sItem.CheckStatus != "" && sItem.CheckStatus != "unchecked" {
						merged.CheckStatus = sItem.CheckStatus
						merged.CheckSummary = sItem.CheckSummary
						merged.CheckedAt = sItem.CheckedAt
					}
					if sc, keep := ScoreAndClassifyResource(merged, a.plan); keep {
						a.byKey[sItem.CanonicalKey] = sc
					}
				}
			}
		}
	}

	// 计算本次需要增量推送给前端的新增或实质性升级（补全了提取码/更好标题/新验链状态）的资源
	delta := make([]store.Resource, 0, len(toPersist))
	seenInBatch := make(map[string]bool, len(toPersist))
	for _, item := range toPersist {
		if seenInBatch[item.CanonicalKey] {
			continue
		}
		seenInBatch[item.CanonicalKey] = true
		cur, ok := a.byKey[item.CanonicalKey]
		if !ok || !matchesDriveFilter(cur.DriveType, a.driveFilter) {
			continue
		}
		fp := resourceFingerprint(cur)
		if a.emittedFp[cur.CanonicalKey] == fp {
			continue
		}
		a.emittedFp[cur.CanonicalKey] = fp
		delta = append(delta, cur)
	}
	if len(delta) > 1 {
		SortResources(delta, a.plan.AllowNonVideo)
	}

	allNow := make([]store.Resource, 0, len(a.byKey))
	for _, v := range a.byKey {
		allNow = append(allNow, v)
	}
	_, stats := summarizeAndFilter(allNow, a.driveFilter, a.sourcesDone, a.sourcesTotal, false, a.start, a.warnings)
	return delta, stats
}

func (a *streamAggregator) finalize() ([]store.Resource, []string) {
	a.mu.Lock()
	all := make([]store.Resource, 0, len(a.byKey))
	for _, v := range a.byKey {
		if sc, keep := ScoreAndClassifyResource(v, a.plan); keep {
			all = append(all, sc)
		}
	}
	warns := append([]string(nil), a.warnings...)
	a.mu.Unlock()

	if len(all) > 0 {
		if hydrated, err := a.st.UpsertResourcesBatch(all); err == nil && len(hydrated) == len(all) {
			for i := range hydrated {
				if sc, keep := ScoreAndClassifyResource(hydrated[i], a.plan); keep {
					all[i] = sc
				}
			}
		}
		SortResources(all, a.plan.AllowNonVideo)
	}
	return all, warns
}

func resourceFingerprint(r store.Resource) string {
	return r.Title + "|" + r.Passcode + "|" + r.CheckStatus + "|" + r.SizeLabel
}

func normalizeDriveFilter(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "" || d == "all" || d == "全部" {
		return ""
	}
	return d
}

func matchesDriveFilter(driveType, filter string) bool {
	if filter == "" {
		return true
	}
	return strings.EqualFold(driveType, filter)
}

func summarizeAndFilter(all []store.Resource, driveFilter string, sourcesDone, sourcesTotal int, cached bool, start time.Time, warnings []string) ([]store.Resource, SearchStats) {
	driveCounts := make(map[string]int, 8)
	filtered := make([]store.Resource, 0, len(all))
	primaryCnt := 0
	mentionCnt := 0

	for _, item := range all {
		driveCounts[item.DriveType]++
		if !matchesDriveFilter(item.DriveType, driveFilter) {
			continue
		}
		filtered = append(filtered, item)
		if item.MatchLevel == "mention" {
			mentionCnt++
		} else {
			primaryCnt++
		}
	}

	stats := SearchStats{
		Total:        len(filtered),
		PrimaryCount: primaryCnt,
		MentionCount: mentionCnt,
		DriveCounts:  driveCounts,
		SourcesDone:  sourcesDone,
		SourcesTotal: sourcesTotal,
		Cached:       cached,
		ElapsedMS:    time.Since(start).Milliseconds(),
		Warnings:     append([]string(nil), warnings...),
	}
	return filtered, stats
}
