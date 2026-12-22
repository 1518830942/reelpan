package media

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

const maxUpstreamBodyBytes = 4 << 20 // 单个 JSON 响应最大读取 4 MiB

var fallbackHotSeeds = []string{
	"星际穿越", "肖申克的救赎", "盗梦空间", "流浪地球2",
	"奥本海默", "庆余年", "漫长的季节", "千与千寻",
	"周处除三害", "疯狂动物城", "绝命毒师", "老友记",
	"沙丘2", "无人生还", "黑客帝国", "让子弹飞",
}

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Service 提供影视发现、11 大榜单、中英/拼音联想与三源详情聚合能力。
type Service struct {
	st     *store.Store
	router *netrouter.Router

	directDoer httpDoer
	splitDoer  httpDoer

	doubanMobileBase  string
	doubanWebBase     string
	maoyanBase        string
	bangumiBase       string
	pinyinSuggestBase string
	nowFunc           func() time.Time

	flights mediaFlightGroup
}

func NewService(st *store.Store, router *netrouter.Router) *Service {
	if router == nil {
		router = netrouter.NewRouter("")
	}
	return &Service{
		st:                st,
		router:            router,
		directDoer:        router.DirectClient(),
		splitDoer:         router.SplitClient(),
		doubanMobileBase:  "https://m.douban.com",
		doubanWebBase:     "https://movie.douban.com",
		maoyanBase:        "https://m.maoyan.com",
		bangumiBase:       "https://api.bgm.tv",
		pinyinSuggestBase: "https://s.search.bilibili.com",
		nowFunc:           time.Now,
	}
}

// Catalog 返回全部 11 大影视发现榜单及子标签元数据（深拷贝防止调用方意外篡改）。
func (s *Service) Catalog() []CatalogCategory {
	out := make([]CatalogCategory, len(defaultCatalog))
	for i, c := range defaultCatalog {
		cp := c
		cp.Tags = append([]string(nil), c.Tags...)
		out[i] = cp
	}
	return out
}

// Discover 拉取指定榜单分页数据，支持细分筛选与 HideUnrated 最多 4 页探测推进真实游标。
func (s *Service) Discover(ctx context.Context, p DiscoverParams) (DiscoverPage, error) {
	mainID := strings.TrimSpace(p.Main)
	if mainID == "" {
		mainID = "movie_hot"
	}
	p.Main = mainID

	cat, ok := findCategory(mainID)
	if !ok {
		return DiscoverPage{}, fmt.Errorf("%w: %s", ErrUnsupportedCategory, mainID)
	}

	tag := resolveCategoryTag(cat, p.Tag)
	p.Tag = tag
	if p.Start < 0 {
		p.Start = 0
	}
	if p.Limit <= 0 {
		p.Limit = 20
	}
	if p.Limit > 60 {
		p.Limit = 60
	}

	var (
		page DiscoverPage
		err  error
	)
	switch cat.Source {
	case "douban":
		page, err = s.discoverDouban(ctx, p, tag)
	case "maoyan":
		page, err = s.discoverMaoyanBoxOffice(ctx, p, tag)
	case "bangumi":
		page, err = s.discoverBangumiCalendar(ctx, p, tag)
	default:
		return DiscoverPage{}, ErrUnsupportedCategory
	}
	if err != nil {
		return DiscoverPage{}, err
	}
	if page.Items == nil {
		page.Items = []MediaCard{}
	}
	return page, nil
}

// GetDetail 获取豆瓣 / 猫眼 / Bangumi 影视详情，严格拦截路径穿越并实时回填个人片单状态。
func (s *Service) GetDetail(ctx context.Context, source, mediaType, id string) (*MediaDetail, error) {
	cleanSrc, cleanID, err := sanitizeMediaID(source, id)
	if err != nil {
		return nil, err
	}
	mt := strings.ToLower(strings.TrimSpace(mediaType))

	var det *MediaDetail
	switch cleanSrc {
	case "douban":
		det, err = s.fetchDoubanDetail(ctx, mt, cleanID)
	case "maoyan":
		det, err = s.fetchMaoyanDetail(ctx, cleanID)
	case "bangumi":
		det, err = s.fetchBangumiDetail(ctx, cleanID)
	default:
		return nil, fmt.Errorf("不支持的数据源 %q", cleanSrc)
	}
	if err != nil {
		return nil, err
	}

	// 复制详情副本再叠加用户实时片单状态，避免污染共享缓存结构
	out := *det
	out.Aliases = append([]string(nil), det.Aliases...)
	out.Genres = append([]string(nil), det.Genres...)
	out.Regions = append([]string(nil), det.Regions...)
	out.Directors = append([]string(nil), det.Directors...)
	out.Actors = append([]string(nil), det.Actors...)
	ensureDetailSlices(&out)

	if s.st != nil {
		wl, _ := s.st.GetWatchlistItem(cleanSrc, cleanID)
		if wl == nil && strings.TrimSpace(id) != cleanID {
			wl, _ = s.st.GetWatchlistItem(cleanSrc, strings.TrimSpace(id))
		}
		if wl != nil {
			out.WatchStatus = wl.Status
			out.WatchedAt = wl.WatchedAt
			out.PersonalRating = wl.PersonalRating
			out.WatchNote = wl.Note
		}
	}
	return &out, nil
}

// Suggest 融合本地历史、豆瓣联想与猫眼拼音检索，输出带中英原名别名的搜索建议。
func (s *Service) Suggest(ctx context.Context, query string, limit int) ([]SuggestItem, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 30 {
		limit = 30
	}
	q := strings.TrimSpace(query)

	if q == "" {
		out := make([]SuggestItem, 0, limit)
		if s.st != nil {
			hist, _ := s.st.SuggestLocalHistory("", limit)
			for _, kw := range hist {
				if strings.TrimSpace(kw) != "" {
					out = append(out, SuggestItem{
						Title:  strings.TrimSpace(kw),
						Source: "history",
					})
				}
			}
		}
		return out, nil
	}

	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var (
		wg          sync.WaitGroup
		doubanItems []SuggestItem
		maoyanItems []SuggestItem
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		doubanItems, _ = s.suggestDouban(sctx, q, limit)
	}()
	go func() {
		defer wg.Done()
		maoyanItems, _ = s.suggestMaoyan(sctx, q, limit)
	}()
	wg.Wait()

	// 纯拼音增强：
	// 1. 若猫眼已通过拼音命中中文片名但缺豆瓣条目，用首条中文名补查豆瓣以获取更全的外文别名与年份；
	// 2. 若猫眼与豆瓣对剧集/老片纯拼音（如 wurenshenghuan）均未直接命中，走国内直连建议还原汉字后再查豆瓣。
	if isLikelyPinyin(q) && len(doubanItems) == 0 {
		if len(maoyanItems) > 0 && containsHan(maoyanItems[0].Title) {
			if extra, err := s.suggestDouban(sctx, maoyanItems[0].Title, limit); err == nil && len(extra) > 0 {
				doubanItems = extra
			}
		} else if len(maoyanItems) == 0 {
			if cn := s.resolvePinyinToChinese(sctx, q); cn != "" {
				var wg2 sync.WaitGroup
				wg2.Add(2)
				go func() {
					defer wg2.Done()
					doubanItems, _ = s.suggestDouban(sctx, cn, limit)
				}()
				go func() {
					defer wg2.Done()
					maoyanItems, _ = s.suggestMaoyan(sctx, cn, limit)
				}()
				wg2.Wait()
			}
		}
	}

	out := make([]SuggestItem, 0, limit)
	seenHistory := make(map[string]struct{}, 4)
	if s.st != nil {
		histLimit := 3
		if limit < histLimit {
			histLimit = limit
		}
		hist, _ := s.st.SuggestLocalHistory(q, histLimit)
		for _, kw := range hist {
			kw = strings.TrimSpace(kw)
			if kw == "" {
				continue
			}
			key := normalizeTitleKey(kw)
			seenHistory[key] = struct{}{}
			out = append(out, SuggestItem{
				Title:  kw,
				Source: "history",
			})
		}
	}

	mergedMedia := mergeMediaSuggestions(doubanItems, maoyanItems)
	for _, it := range mergedMedia {
		if len(out) >= limit {
			break
		}
		out = append(out, it)
	}
	return out, nil
}

func mergeMediaSuggestions(doubanItems, maoyanItems []SuggestItem) []SuggestItem {
	out := make([]SuggestItem, 0, len(doubanItems)+len(maoyanItems))
	idxByTitleYear := make(map[string]int, len(doubanItems)+len(maoyanItems))
	idxByTitleOnly := make(map[string]int, len(doubanItems)+len(maoyanItems))

	for _, it := range doubanItems {
		tKey := normalizeTitleKey(it.Title)
		if tKey == "" {
			continue
		}
		idx := len(out)
		out = append(out, it)
		if it.Year != "" {
			idxByTitleYear[tKey+":"+it.Year] = idx
		}
		if _, exists := idxByTitleOnly[tKey]; !exists {
			idxByTitleOnly[tKey] = idx
		}
	}

	for _, my := range maoyanItems {
		tKey := normalizeTitleKey(my.Title)
		if tKey == "" {
			continue
		}
		matchIdx := -1
		if my.Year != "" {
			if idx, ok := idxByTitleYear[tKey+":"+my.Year]; ok {
				matchIdx = idx
			}
		}
		if matchIdx < 0 {
			if idx, ok := idxByTitleOnly[tKey]; ok {
				if out[idx].Year == "" || my.Year == "" || out[idx].Year == my.Year {
					matchIdx = idx
				}
			}
		}

		if matchIdx >= 0 {
			existing := &out[matchIdx]
			combined := append([]string(nil), existing.Aliases...)
			combined = append(combined, my.Aliases...)
			existing.Aliases = cleanSearchAliases(existing.Title, combined...)
			if existing.PosterURL == "" && my.PosterURL != "" {
				existing.PosterURL = my.PosterURL
			}
			if existing.Year == "" && my.Year != "" {
				existing.Year = my.Year
			}
			if existing.Subtitle == "" && my.Subtitle != "" {
				existing.Subtitle = my.Subtitle
			}
			continue
		}

		idx := len(out)
		out = append(out, my)
		if my.Year != "" {
			idxByTitleYear[tKey+":"+my.Year] = idx
		}
		if _, exists := idxByTitleOnly[tKey]; !exists {
			idxByTitleOnly[tKey] = idx
		}
	}
	return out
}

// ResolveAliases 将中文片名、英文片名或纯拼音扩展为高置信度的中英双语检索关键词组（辅助搜盘引擎提升召回率），
// 严格按首选作品年份锚定消歧，防止不同年份的同名异片（如 2026《冷藏 チルド》与 2010《冷藏 Cold Storage》）串台污染别名。
func (s *Service) ResolveAliases(ctx context.Context, keyword string) []string {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return nil
	}

	cacheKey := "media:aliases:v2:" + strings.ToLower(kw)
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var list []string
			if json.Unmarshal(cached, &list) == nil && len(list) > 0 {
				return list
			}
		}
	}

	collected := []string{kw}
	normKW := normalizeTitleKey(kw)

	// 1. 优先匹配本地个人片单已保存的原名与别名
	if s.st != nil {
		if wl, err := s.st.ListWatchlist("all"); err == nil {
			for _, item := range wl {
				if normalizeTitleKey(item.Title) == normKW || (item.OriginalTitle != "" && strings.EqualFold(strings.TrimSpace(item.OriginalTitle), kw)) {
					collected = append(collected, item.Title)
					if item.OriginalTitle != "" {
						collected = append(collected, item.OriginalTitle)
					}
					collected = append(collected, item.Aliases...)
					break
				}
			}
		}
	}

	// 2. 通过 Suggest（豆瓣 + 猫眼拼音）解析中英文片名与别名，并严格锁定单一同名主作品防异片串台
	rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	suggestions, _ := s.Suggest(rctx, kw, 8)
	matchedExact := false
	var matchedDoubanID, matchedMediaType, anchorYear, anchorTitleKey string

	// 2a. 优先寻找片名精确一致的首选条目（豆瓣热度优先于猫眼老片）
	primaryIdx := -1
	for i, sug := range suggestions {
		if sug.Source == "history" || normalizeTitleKey(sug.Title) != normKW {
			continue
		}
		if primaryIdx < 0 || (suggestions[primaryIdx].Source != "douban" && sug.Source == "douban") {
			primaryIdx = i
		}
		if suggestions[primaryIdx].Source == "douban" {
			break
		}
	}

	if primaryIdx >= 0 {
		matchedExact = true
		anchor := suggestions[primaryIdx]
		anchorYear = strings.TrimSpace(anchor.Year)
		anchorTitleKey = normalizeTitleKey(anchor.Title)
		collected = append(collected, anchor.Title)
		collected = append(collected, anchor.Aliases...)
		if anchor.Source == "douban" {
			matchedDoubanID = anchor.MediaID
			matchedMediaType = anchor.MediaType
		}

		// 仅合并年份兼容（同一年份或其中一方未标年份）的同一部作品补充别名，绝不合并不同年份的同名异片
		for i, sug := range suggestions {
			if i == primaryIdx || sug.Source == "history" || normalizeTitleKey(sug.Title) != anchorTitleKey {
				continue
			}
			sugYear := strings.TrimSpace(sug.Year)
			if anchorYear != "" && sugYear != "" && anchorYear != sugYear {
				continue
			}
			if anchorYear == "" && sugYear != "" {
				anchorYear = sugYear
			}
			collected = append(collected, sug.Aliases...)
			if sug.Source == "douban" && matchedDoubanID == "" {
				matchedDoubanID = sug.MediaID
				matchedMediaType = sug.MediaType
			}
		}
	} else {
		// 2b. 片名未直接命中时，再匹配外文原名或港台译名精确命中项（同样按首条高置信度作品锁定年份）
		aliasIdx := -1
		for i, sug := range suggestions {
			if sug.Source == "history" {
				continue
			}
			hit := false
			for _, al := range sug.Aliases {
				if strings.EqualFold(strings.TrimSpace(al), kw) || normalizeTitleKey(al) == normKW {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			if aliasIdx < 0 || (suggestions[aliasIdx].Source != "douban" && sug.Source == "douban") {
				aliasIdx = i
			}
			if suggestions[aliasIdx].Source == "douban" {
				break
			}
		}

		if aliasIdx >= 0 {
			matchedExact = true
			anchor := suggestions[aliasIdx]
			anchorYear = strings.TrimSpace(anchor.Year)
			anchorTitleKey = normalizeTitleKey(anchor.Title)
			collected = append(collected, anchor.Title)
			collected = append(collected, anchor.Aliases...)
			if anchor.Source == "douban" {
				matchedDoubanID = anchor.MediaID
				matchedMediaType = anchor.MediaType
			}
		}
	}

	// 若输入为纯拼音/英文且尚未精确命中别名（例如输入 xingjichuanyue 或 wurenshenghuan），采用首条高置信度影视结果的中英片名
	if !matchedExact && isPureASCIIAlphaNum(kw) {
		for _, sug := range suggestions {
			if sug.Source == "history" || strings.TrimSpace(sug.Title) == "" {
				continue
			}
			collected = append(collected, sug.Title)
			collected = append(collected, sug.Aliases...)
			if sug.Source == "douban" && matchedDoubanID == "" {
				matchedDoubanID = sug.MediaID
				matchedMediaType = sug.MediaType
			}
			break
		}
	}

	// 若命中了豆瓣条目，但联想接口仅返回了假名/小语种原名而缺少英文别名或港台中文译名（例如 2026《冷藏》联想仅含「チルド」，详情含「全家就弑你家 / AnyMart」），
	// 快速读取详情（24h 本地缓存）补齐高召回率港台译名与英文片名。
	if matchedDoubanID != "" && (!hasASCIIAlias(kw, collected) || len(uniqueStrings(collected)) <= 2) {
		dctx, dcancel := context.WithTimeout(rctx, 2*time.Second)
		if det, err := s.fetchDoubanDetail(dctx, matchedMediaType, matchedDoubanID); err == nil && det != nil {
			if det.OriginalTitle != "" {
				collected = append(collected, det.OriginalTitle)
			}
			collected = append(collected, det.Aliases...)
		}
		dcancel()
	}

	// 按「输入原词 -> 港台/中文译名 -> 英文/拉丁别名 -> 其他语种原名」优先级排列，确保网盘二次补查优先命中高产词
	deduped := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	for _, item := range collected {
		t := strings.TrimSpace(regionSuffixRegex.ReplaceAllString(strings.TrimSpace(item), ""))
		if t == "" || len([]rune(t)) < 2 {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, t)
	}
	if len(deduped) == 0 {
		return []string{kw}
	}

	finalList := prioritizeResolvedAliases(kw, deduped, 6)

	if len(finalList) > 1 && s.st != nil {
		if payload, err := json.Marshal(finalList); err == nil {
			_ = s.st.SetCache(cacheKey, payload, 12*time.Hour)
		}
	}
	return finalList
}

func hasASCIIAlias(kw string, items []string) bool {
	kwNorm := normalizeTitleKey(kw)
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t == "" || normalizeTitleKey(t) == kwNorm {
			continue
		}
		if isPureASCIIAlphaNum(t) {
			return true
		}
	}
	return false
}

func prioritizeResolvedAliases(kw string, deduped []string, maxLen int) []string {
	if len(deduped) <= 1 {
		return deduped
	}
	kwLower := strings.ToLower(strings.TrimSpace(kw))
	var head, cjkList, asciiList, otherList []string
	for _, item := range deduped {
		if strings.ToLower(item) == kwLower && len(head) == 0 {
			head = append(head, item)
			continue
		}
		switch {
		case containsHan(item):
			cjkList = append(cjkList, item)
		case isPureASCIIAlphaNum(item):
			asciiList = append(asciiList, item)
		default:
			otherList = append(otherList, item)
		}
	}
	merged := make([]string, 0, len(deduped))
	merged = append(merged, head...)
	merged = append(merged, cjkList...)
	merged = append(merged, asciiList...)
	merged = append(merged, otherList...)
	if len(merged) > maxLen {
		merged = merged[:maxLen]
	}
	return merged
}

// NetworkTrending 获取纯网络实时热点电影榜单（完全不混入本地个人搜索历史或个人片单）：
// - mode="realtime"（兼容 "24h"）：优先拉取豆瓣「实时热门电影」(movie_real_time_hotest)，不足部分由「院线正在热映」与猫眼实时榜补齐；
// - mode="popular"（兼容 "all"/"hot"）：优先拉取豆瓣「近期热门电影」(movie_hot)，不足部分由「一周口碑电影榜」补齐。
func (s *Service) NetworkTrending(ctx context.Context, mode string, limit int) []TrendingItem {
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}

	out := make([]TrendingItem, 0, limit)
	seen := make(map[string]struct{}, limit*2)

	addCard := func(title string, rating float64, year string) {
		if len(out) >= limit {
			return
		}
		t := strings.TrimSpace(title)
		if t == "" || len([]rune(t)) < 2 {
			return
		}
		key := strings.ToLower(t)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, TrendingItem{
			Keyword: t,
			Rating:  rating,
			Year:    strings.TrimSpace(year),
			Count:   int64(limit - len(out)),
		})
	}

	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	normMode := strings.ToLower(strings.TrimSpace(mode))
	isPopular := normMode == "popular" || normMode == "hot" || normMode == "all"

	if !isPopular {
		// 1. 实时热榜：豆瓣全网实时关注热度电影 (movie_real_time_hotest) -> 院线热映 -> 猫眼票房榜
		fetcher := s.makeCollectionFetcher(tctx, "movie_real_time_hotest", "movie", false, false)
		if slots, _, err := fetcher(0, limit); err == nil {
			for _, sl := range slots {
				if sl.valid {
					addCard(sl.card.Title, sl.card.Rating, sl.card.Year)
				}
			}
		}
		for _, catID := range []string{"movie_showing", "maoyan_boxoffice", "movie_hot"} {
			if len(out) >= limit {
				break
			}
			if page, err := s.Discover(tctx, DiscoverParams{Main: catID, Limit: limit}); err == nil {
				for _, it := range page.Items {
					addCard(it.Title, it.Rating, it.Year)
				}
			}
		}
	} else {
		// 2. 近期热门：豆瓣近期热门流媒体/新片 (movie_hot) -> 一周口碑电影榜 (movie_weekly)
		for _, catID := range []string{"movie_hot", "movie_weekly", "movie_showing"} {
			if len(out) >= limit {
				break
			}
			if page, err := s.Discover(tctx, DiscoverParams{Main: catID, Limit: limit}); err == nil {
				for _, it := range page.Items {
					addCard(it.Title, it.Rating, it.Year)
				}
			}
		}
	}

	// 仅当离线或上游全部不可达导致结果仍不足时，才用内置经典电影兜底
	for _, fb := range fallbackHotSeeds {
		if len(out) >= limit {
			break
		}
		addCard(fb, 0, "")
	}

	return out
}

// HotSeedKeywords 生成用于热门预热的纯网络精选影视关键词列表（不混入个人本地搜索历史）。
func (s *Service) HotSeedKeywords(ctx context.Context, limit int) []string {
	if limit <= 0 {
		limit = 12
	}
	if limit > 50 {
		limit = 50
	}
	trending := s.NetworkTrending(ctx, "popular", limit)
	out := make([]string, 0, len(trending))
	for _, item := range trending {
		out = append(out, item.Keyword)
	}
	return out
}

func (s *Service) fetchRawWithFlight(_ context.Context, flightKey string, fn func() ([]byte, error)) ([]byte, error) {
	return s.flights.doBytes(flightKey, fn)
}

func (s *Service) doGET(ctx context.Context, doer httpDoer, targetURL string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := doer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("上游服务返回状态码 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxUpstreamBodyBytes {
		return nil, fmt.Errorf("上游响应体积超出限制")
	}
	return body, nil
}

func findCategory(id string) (CatalogCategory, bool) {
	for _, c := range defaultCatalog {
		if c.ID == id {
			return c, true
		}
	}
	if id == legacyWeeklyCategory.ID {
		return legacyWeeklyCategory, true
	}
	return CatalogCategory{}, false
}

func resolveCategoryTag(cat CatalogCategory, rawTag string) string {
	t := strings.TrimSpace(rawTag)
	if t == "" {
		return cat.DefaultTag
	}
	for _, allowed := range cat.Tags {
		if allowed == t {
			return t
		}
	}
	if (t == "全部" || t == "all") && cat.DefaultTag != "" {
		return cat.DefaultTag
	}
	return cat.DefaultTag
}

func ensureDetailSlices(det *MediaDetail) {
	if det == nil {
		return
	}
	if det.Directors == nil {
		det.Directors = []string{}
	}
	if det.Actors == nil {
		det.Actors = []string{}
	}
}
