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

// ResolveAliases 将中文片名、英文片名或纯拼音扩展为高置信度的中英双语检索关键词组（辅助搜盘引擎提升召回率）。
func (s *Service) ResolveAliases(ctx context.Context, keyword string) []string {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return nil
	}

	cacheKey := "media:aliases:v1:" + strings.ToLower(kw)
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

	// 2. 通过 Suggest（豆瓣 + 猫眼拼音）解析中英文片名与别名
	rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	suggestions, _ := s.Suggest(rctx, kw, 8)
	matchedExact := false
	var matchedDoubanID, matchedMediaType string

	for _, sug := range suggestions {
		if sug.Source == "history" {
			continue
		}
		if normalizeTitleKey(sug.Title) == normKW {
			matchedExact = true
			collected = append(collected, sug.Title)
			collected = append(collected, sug.Aliases...)
			if sug.Source == "douban" && matchedDoubanID == "" {
				matchedDoubanID = sug.MediaID
				matchedMediaType = sug.MediaType
			}
			continue
		}
		for _, al := range sug.Aliases {
			if strings.EqualFold(strings.TrimSpace(al), kw) || normalizeTitleKey(al) == normKW {
				matchedExact = true
				collected = append(collected, sug.Title)
				collected = append(collected, sug.Aliases...)
				if sug.Source == "douban" && matchedDoubanID == "" {
					matchedDoubanID = sug.MediaID
					matchedMediaType = sug.MediaType
				}
				break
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

	// 若命中了豆瓣条目但联想接口未返回外文别名（例如回退到了移动端微信搜索接口），尝试快速读取详情补齐原名与港台译名
	if len(uniqueStrings(collected)) <= 1 && matchedDoubanID != "" {
		dctx, dcancel := context.WithTimeout(rctx, 2*time.Second)
		if det, err := s.fetchDoubanDetail(dctx, matchedMediaType, matchedDoubanID); err == nil && det != nil {
			if det.OriginalTitle != "" {
				collected = append(collected, det.OriginalTitle)
			}
			collected = append(collected, det.Aliases...)
		}
		dcancel()
	}

	finalList := make([]string, 0, 6)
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
		finalList = append(finalList, t)
		if len(finalList) >= 6 {
			break
		}
	}
	if len(finalList) == 0 {
		finalList = []string{kw}
	}

	if len(finalList) > 1 && s.st != nil {
		if payload, err := json.Marshal(finalList); err == nil {
			_ = s.st.SetCache(cacheKey, payload, 12*time.Hour)
		}
	}
	return finalList
}

// HotSeedKeywords 生成用于热搜榜冷启动与热门预热的精选影视关键词列表。
func (s *Service) HotSeedKeywords(ctx context.Context, limit int) []string {
	if limit <= 0 {
		limit = 12
	}
	if limit > 50 {
		limit = 50
	}

	seeds := make([]string, 0, limit*2)
	addSeed := func(title string) {
		t := strings.TrimSpace(title)
		if t != "" && len([]rune(t)) >= 2 {
			seeds = append(seeds, t)
		}
	}

	if s.st != nil {
		if hot, err := s.st.HotKeywords("24h", limit); err == nil {
			for _, h := range hot {
				addSeed(h.Keyword)
			}
		}
		if wl, err := s.st.ListWatchlist("want"); err == nil {
			for _, w := range wl {
				addSeed(w.Title)
				if len(uniqueStrings(seeds)) >= limit {
					break
				}
			}
		}
	}

	if len(uniqueStrings(seeds)) < limit {
		hctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		for _, catID := range []string{"movie_hot", "tv_drama", "maoyan_boxoffice"} {
			page, err := s.Discover(hctx, DiscoverParams{
				Main:  catID,
				Limit: limit,
			})
			if err == nil {
				for _, it := range page.Items {
					addSeed(it.Title)
				}
			}
			if len(uniqueStrings(seeds)) >= limit {
				break
			}
		}
		cancel()
	}

	for _, fb := range fallbackHotSeeds {
		addSeed(fb)
	}

	uniq := uniqueStrings(seeds)
	if len(uniq) > limit {
		uniq = uniq[:limit]
	}
	return uniq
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
