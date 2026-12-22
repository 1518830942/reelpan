package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/1518830942/reelpan/internal/store"
)

type CatalogCategory struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Group           string   `json:"group"`  // "movie" | "tv" | "special"
	Source          string   `json:"source"` // "douban" | "maoyan" | "bangumi"
	Tags            []string `json:"tags"`
	DefaultTag      string   `json:"default_tag"`
	SupportsFilters bool     `json:"supports_filters"`
}

type MediaCard struct {
	ID            string   `json:"id"`
	Source        string   `json:"source"`
	MediaType     string   `json:"media_type"` // "movie" | "tv" | "anime" | "variety"
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title,omitempty"`
	Aliases       []string `json:"aliases,omitempty"`
	Year          string   `json:"year"`
	Rating        float64  `json:"rating"`
	RatingCount   int      `json:"rating_count,omitempty"`
	PosterURL     string   `json:"poster_url"`
	Subtitle      string   `json:"subtitle"`
	Genres        []string `json:"genres,omitempty"`
	Regions       []string `json:"regions,omitempty"`
	Badge         string   `json:"badge,omitempty"`
}

type MediaDetail struct {
	MediaCard
	Summary        string   `json:"summary"`
	Directors      []string `json:"directors"`
	Actors         []string `json:"actors"`
	Duration       string   `json:"duration,omitempty"`
	Episodes       int      `json:"episodes,omitempty"`
	ExternalURL    string   `json:"external_url,omitempty"`
	WatchStatus    string   `json:"watch_status,omitempty"`
	WatchedAt      string   `json:"watched_at,omitempty"`
	PersonalRating float64  `json:"personal_rating,omitempty"`
	WatchNote      string   `json:"watch_note,omitempty"`
}

type DiscoverParams struct {
	Main        string
	Tag         string
	Genre       string
	Region      string
	Year        string
	Sort        string // "T" | "R" | "S"
	Start       int
	Limit       int
	HideUnrated bool
	Refresh     bool
}

type DiscoverPage struct {
	Main      string      `json:"main"`
	Tag       string      `json:"tag"`
	Items     []MediaCard `json:"items"`
	Start     int         `json:"start"`
	NextStart int         `json:"next_start"`
	HasMore   bool        `json:"has_more"`
	Total     int         `json:"total,omitempty"`
}

type SuggestItem struct {
	Title     string   `json:"title"`
	Subtitle  string   `json:"subtitle,omitempty"`
	Year      string   `json:"year,omitempty"`
	MediaID   string   `json:"media_id,omitempty"`
	Source    string   `json:"source"` // "history" | "douban" | "maoyan"
	MediaType string   `json:"media_type,omitempty"`
	PosterURL string   `json:"poster_url,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
}

// TrendingItem 表示全网实时关注/近期热门的焦点电影条目（纯网络热度数据，不混入个人本地搜索历史）。
type TrendingItem struct {
	Keyword string  `json:"keyword"`
	Rating  float64 `json:"rating,omitempty"`
	Year    string  `json:"year,omitempty"`
	Count   int64   `json:"count"`
}

var (
	ErrInvalidMediaID      = errors.New("非法的影视条目编号")
	ErrUnsupportedCategory = errors.New("不支持的影视榜单分类")
)

var (
	movieRegionTags = []string{"全部", "华语", "欧美", "韩国", "日本"}
	periodRankTags  = []string{"周榜", "月榜", "半年榜", "年榜", "2025年度", "2024年度"}
	movieGenreTags  = []string{
		"科幻", "悬疑", "喜剧", "动作", "犯罪", "剧情", "爱情", "动画", "惊悚",
		"恐怖", "奇幻", "冒险", "战争", "历史", "传记", "灾难", "武侠", "纪录片",
	}
	tvGenreTags = []string{
		"悬疑", "犯罪", "喜剧", "剧情", "爱情", "科幻", "古装",
		"家庭", "历史", "奇幻", "动作", "惊悚", "战争", "动画",
	}
)

var legacyWeeklyCategory = CatalogCategory{
	ID:              "movie_weekly",
	Name:            "一周口碑电影榜",
	Group:           "rank",
	Source:          "douban",
	Tags:            []string{"全部"},
	DefaultTag:      "全部",
	SupportsFilters: false,
}

// defaultCatalog 完整覆盖周期榜（周/月/半年/年）、电影与剧集官方类型 Top 榜、原站 6 大豆瓣分类及特色扩展榜（共 14 个）。
var defaultCatalog = []CatalogCategory{
	{
		ID:              "movie_period_rank",
		Name:            "电影周期榜",
		Group:           "rank",
		Source:          "douban",
		Tags:            periodRankTags,
		DefaultTag:      "周榜",
		SupportsFilters: false,
	},
	{
		ID:              "tv_period_rank",
		Name:            "剧集周期榜",
		Group:           "rank",
		Source:          "douban",
		Tags:            periodRankTags,
		DefaultTag:      "周榜",
		SupportsFilters: false,
	},
	{
		ID:              "movie_genre_rank",
		Name:            "电影类型榜",
		Group:           "rank",
		Source:          "douban",
		Tags:            movieGenreTags,
		DefaultTag:      "科幻",
		SupportsFilters: false,
	},
	{
		ID:              "tv_genre_rank",
		Name:            "剧集类型榜",
		Group:           "rank",
		Source:          "douban",
		Tags:            tvGenreTags,
		DefaultTag:      "悬疑",
		SupportsFilters: false,
	},
	{
		ID:              "movie_hot",
		Name:            "热门电影",
		Group:           "movie",
		Source:          "douban",
		Tags:            movieRegionTags,
		DefaultTag:      "全部",
		SupportsFilters: true,
	},
	{
		ID:              "tv_drama",
		Name:            "热门剧集",
		Group:           "tv",
		Source:          "douban",
		Tags:            []string{"综合", "国产剧", "欧美剧", "日剧", "韩剧", "动画", "纪录片"},
		DefaultTag:      "综合",
		SupportsFilters: true,
	},
	{
		ID:              "movie_top250",
		Name:            "豆瓣 Top250",
		Group:           "rank",
		Source:          "douban",
		Tags:            []string{"全部"},
		DefaultTag:      "全部",
		SupportsFilters: false,
	},
	{
		ID:              "movie_showing",
		Name:            "院线正在热映",
		Group:           "movie",
		Source:          "douban",
		Tags:            []string{"全部"},
		DefaultTag:      "全部",
		SupportsFilters: false,
	},
	{
		ID:              "maoyan_boxoffice",
		Name:            "猫眼实时票房榜",
		Group:           "rank",
		Source:          "maoyan",
		Tags:            []string{"全部"},
		DefaultTag:      "全部",
		SupportsFilters: false,
	},
	{
		ID:              "movie_latest",
		Name:            "最新电影",
		Group:           "movie",
		Source:          "douban",
		Tags:            movieRegionTags,
		DefaultTag:      "全部",
		SupportsFilters: true,
	},
	{
		ID:              "movie_top",
		Name:            "豆瓣高分",
		Group:           "movie",
		Source:          "douban",
		Tags:            movieRegionTags,
		DefaultTag:      "全部",
		SupportsFilters: true,
	},
	{
		ID:              "movie_underrated",
		Name:            "冷门佳片",
		Group:           "movie",
		Source:          "douban",
		Tags:            movieRegionTags,
		DefaultTag:      "全部",
		SupportsFilters: true,
	},
	{
		ID:              "tv_variety",
		Name:            "热门综艺",
		Group:           "tv",
		Source:          "douban",
		Tags:            []string{"综合", "国内", "国外"},
		DefaultTag:      "综合",
		SupportsFilters: true,
	},
	{
		ID:              "bangumi_calendar",
		Name:            "每日新番表",
		Group:           "tv",
		Source:          "bangumi",
		Tags:            []string{"全部", "周一", "周二", "周三", "周四", "周五", "周六", "周日"},
		DefaultTag:      "全部",
		SupportsFilters: false,
	},
}

var (
	yearRegex          = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)
	htmlTagRegex       = regexp.MustCompile(`<[^>]+>`)
	doubanPhotoIDRegex = regexp.MustCompile(`/public/(p\d+\.(?:jpg|jpeg|webp|png))`)
	regionSuffixRegex  = regexp.MustCompile(`\s*[\(（](?:港|台|港/台|香港|台湾|中国香港|中国台湾|大陆|中国大陆|新加坡|马|豆瓣)[\)）]\s*$`)
)

// sanitizeMediaID 严格拦截路径穿越（.. / %2e / 斜杠等），自动剥离 bgm_ / maoyan_ / douban_ 前缀，并限制仅允许字母数字与短横线。
func sanitizeMediaID(source, rawID string) (string, string, error) {
	trimmed := strings.TrimSpace(rawID)
	if trimmed == "" || len(trimmed) > 64 {
		return "", "", ErrInvalidMediaID
	}
	lowerRaw := strings.ToLower(trimmed)
	if strings.Contains(lowerRaw, "..") ||
		strings.ContainsAny(lowerRaw, `/\%?# `) ||
		strings.ContainsAny(lowerRaw, "\r\n\t\x00") {
		return "", "", ErrInvalidMediaID
	}

	src := strings.ToLower(strings.TrimSpace(source))
	cleanID := trimmed

	switch {
	case strings.HasPrefix(lowerRaw, "bgm_"):
		cleanID = trimmed[4:]
		if src == "" || src == "bgm" || src == "douban" {
			src = "bangumi"
		}
	case strings.HasPrefix(lowerRaw, "bangumi_"):
		cleanID = trimmed[8:]
		if src == "" || src == "bgm" || src == "douban" {
			src = "bangumi"
		}
	case strings.HasPrefix(lowerRaw, "maoyan_"):
		cleanID = trimmed[7:]
		if src == "" || src == "douban" {
			src = "maoyan"
		}
	case strings.HasPrefix(lowerRaw, "douban_"):
		cleanID = trimmed[7:]
		if src == "" {
			src = "douban"
		}
	}

	if src == "bgm" {
		src = "bangumi"
	}
	if src == "" {
		src = "douban"
	}
	switch src {
	case "douban", "maoyan", "bangumi":
	default:
		return "", "", fmt.Errorf("不支持的数据源 %q", src)
	}

	if cleanID == "" || len(cleanID) > 48 || cleanID[0] == '-' {
		return "", "", ErrInvalidMediaID
	}
	for i := 0; i < len(cleanID); i++ {
		ch := cleanID[i]
		isAlphaNum := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		if !isAlphaNum && ch != '-' {
			return "", "", ErrInvalidMediaID
		}
	}
	return src, cleanID, nil
}

// cleanPosterURL 保证所有 MediaCard / SuggestItem 存储纯净无代理包裹的上游 https:// 海报地址，并自动修复猫眼 /w.h/ 与豆瓣临时签名图床。
func cleanPosterURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	if strings.Contains(s, "/api/v1/image-proxy?") {
		s = store.StripImageProxyURL(s)
	}
	if s == "" {
		return ""
	}

	// 猫眼 /w.h/ 动态尺寸占位符替换为高清海报尺寸
	if strings.Contains(s, "/w.h/") {
		s = strings.ReplaceAll(s, "/w.h/", "/464.644/")
	}

	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}

	host := strings.ToLower(u.Hostname())
	// 豆瓣微信搜索返回的 qnmob*-sign.doubanio.com 临时签名链接数小时后会过期 403，提取海报编号转换为永久免签名地址
	if strings.Contains(host, "qnmob") && strings.HasSuffix(host, ".doubanio.com") {
		if m := doubanPhotoIDRegex.FindStringSubmatch(u.Path); len(m) == 2 {
			return "https://img1.doubanio.com/view/photo/m_ratio_poster/public/" + m[1]
		}
	}

	// 已知支持 HTTPS 的主流影视海报图床统一升级为 https://
	if u.Scheme == "http" {
		if strings.HasSuffix(host, ".doubanio.com") ||
			strings.HasSuffix(host, ".meituan.net") ||
			strings.HasSuffix(host, ".meituan.com") ||
			strings.HasSuffix(host, ".pipi.cn") ||
			strings.HasSuffix(host, ".bgm.tv") ||
			strings.HasSuffix(host, ".bangumi.tv") ||
			strings.HasSuffix(host, ".hdslb.com") {
			u.Scheme = "https"
			s = u.String()
		}
	}
	return s
}

func extractYear(texts ...string) string {
	for _, t := range texts {
		if m := yearRegex.FindString(t); m != "" {
			return m
		}
	}
	return ""
}

func stripHTMLTags(raw string) string {
	if raw == "" {
		return ""
	}
	clean := htmlTagRegex.ReplaceAllString(raw, "")
	clean = html.UnescapeString(clean)
	return strings.TrimSpace(clean)
}

func splitMultiSep(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == '/' || r == '|' || r == '、'
	})
	return uniqueStrings(parts)
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

// cleanSearchAliases 清洗豆瓣/猫眼别名（去除 "(港)" / "(台)" 等地域尾注与主标题重复项），生成适合网盘检索的纯净别名表。
func cleanSearchAliases(primaryTitle string, rawAliases ...string) []string {
	normPrimary := normalizeTitleKey(primaryTitle)
	candidates := make([]string, 0, len(rawAliases)*2)
	for _, raw := range rawAliases {
		for _, part := range strings.Split(raw, "/") {
			t := strings.TrimSpace(part)
			if t == "" {
				continue
			}
			stripped := strings.TrimSpace(regionSuffixRegex.ReplaceAllString(t, ""))
			if stripped != "" && normalizeTitleKey(stripped) != normPrimary && len([]rune(stripped)) >= 2 {
				candidates = append(candidates, stripped)
			}
		}
	}
	return uniqueStrings(candidates)
}

func normalizeTitleKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer(" ", "", "·", "", ":", "", "：", "", "，", "", ",", "", "。", "", "-", "", "_", "", "《", "", "》", "")
	return replacer.Replace(s)
}

func isPureASCIIAlphaNum(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return false
	}
	hasAlpha := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			hasAlpha = true
			continue
		}
		if (ch >= '0' && ch <= '9') || ch == ' ' || ch == '\'' || ch == '-' {
			continue
		}
		return false
	}
	return hasAlpha
}

func isLikelyPinyin(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 4 || len(s) > 40 || strings.Contains(s, " ") {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

// checkUpstreamErrorObject 检测 HTTP 200 JSON 响应中是否暗藏上游风控/报错对象（防止错误响应毒化 24h 缓存）。
func checkUpstreamErrorObject(raw []byte, requiredAnyKeys ...string) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return errors.New("上游返回空响应")
	}
	if trimmed[0] == '<' {
		return errors.New("上游返回了 HTML 校验页而非 JSON")
	}
	if trimmed[0] != '{' {
		return nil
	}

	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return fmt.Errorf("上游 JSON 解析失败: %w", err)
	}

	// 检查显式 success == false
	if v, ok := probe["success"]; ok {
		var okFlag bool
		if json.Unmarshal(v, &okFlag) == nil && !okFlag {
			return errors.New("上游返回 success=false 错误响应")
		}
	}
	// 检查非零 code / r / status 错误码
	for _, codeKey := range []string{"code", "r"} {
		if v, ok := probe[codeKey]; ok {
			var codeNum int
			if json.Unmarshal(v, &codeNum) == nil && codeNum != 0 {
				msg := extractJSONStringField(probe, "msg", "message", "errmsg", "description")
				if msg != "" {
					return fmt.Errorf("上游返回错误码 %d: %s", codeNum, msg)
				}
				return fmt.Errorf("上游返回错误码 %d", codeNum)
			}
		}
	}
	// 检查显式 error / errmsg 字段
	for _, errKey := range []string{"error", "errmsg"} {
		if v, ok := probe[errKey]; ok && string(v) != "null" && string(v) != `""` {
			return fmt.Errorf("上游返回错误字段 %s", errKey)
		}
	}

	if len(requiredAnyKeys) > 0 {
		hasRequired := false
		for _, k := range requiredAnyKeys {
			if v, ok := probe[k]; ok && string(v) != "null" {
				hasRequired = true
				break
			}
		}
		if !hasRequired {
			msg := extractJSONStringField(probe, "msg", "message", "title", "description")
			if msg != "" {
				return fmt.Errorf("上游响应缺少有效数据: %s", msg)
			}
			return errors.New("上游响应缺少预期的数据字段")
		}
	}
	return nil
}

func extractJSONStringField(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			var s string
			if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// mediaFlight 合并高并发重复上游请求，带 defer + recover() 防死锁。
type mediaFlightCall struct {
	wg  sync.WaitGroup
	val []byte
	err error
}

type mediaFlightGroup struct {
	mu sync.Mutex
	m  map[string]*mediaFlightCall
}

func (g *mediaFlightGroup) doBytes(key string, fn func() ([]byte, error)) (res []byte, retErr error) {
	g.mu.Lock()
	if g.m == nil {
		g.m = make(map[string]*mediaFlightCall)
	}
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err
	}
	c := &mediaFlightCall{}
	c.wg.Add(1)
	g.m[key] = c
	g.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			c.err = fmt.Errorf("媒体上游拉取异常: %v", r)
			c.val = nil
			res = nil
			retErr = c.err
		}
		g.mu.Lock()
		delete(g.m, key)
		g.mu.Unlock()
		c.wg.Done()
	}()

	c.val, c.err = fn()
	return c.val, c.err
}
