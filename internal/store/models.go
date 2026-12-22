package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/1518830942/reelpan/internal/config"
)

type TelegramChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type ExternalPanSouConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
}

type CustomWebhookConfig struct {
	Enabled     bool   `json:"enabled"`
	Name        string `json:"name"`
	URLTemplate string `json:"url_template"`
}

type AppSettings struct {
	ProxyURL             string               `json:"proxy_url"`
	DefaultHideUnrated   bool                 `json:"default_hide_unrated"`
	BuiltinEngineEnabled bool                 `json:"builtin_engine_enabled"`
	SearchConcurrency    int                  `json:"search_concurrency"`
	ChannelTimeoutSec    int                  `json:"channel_timeout_sec"`
	TelegramChannels     []TelegramChannel    `json:"telegram_channels"`
	ExternalPanSou       ExternalPanSouConfig `json:"external_pansou"`
	CustomWebhook        CustomWebhookConfig  `json:"custom_webhook"`
}

func DefaultSettings(initialProxy string, enableBuiltin bool) AppSettings {
	chs := make([]TelegramChannel, 0, len(config.FastWaveChannels))
	for _, id := range config.FastWaveChannels {
		chs = append(chs, TelegramChannel{
			ID:      id,
			Name:    "@" + id,
			Enabled: true,
		})
	}
	return AppSettings{
		ProxyURL:             strings.TrimSpace(initialProxy),
		DefaultHideUnrated:   false,
		BuiltinEngineEnabled: enableBuiltin,
		SearchConcurrency:    16,
		ChannelTimeoutSec:    8,
		TelegramChannels:     chs,
	}
}

type FileNode struct {
	Name      string     `json:"name"`
	IsDir     bool       `json:"is_dir"`
	Size      int64      `json:"size"`
	SizeLabel string     `json:"size_label,omitempty"`
	Children  []FileNode `json:"children,omitempty"`
}

type Resource struct {
	ID            string          `json:"id"`
	CanonicalKey  string          `json:"canonical_key"`
	Title         string          `json:"title"`
	Description   string          `json:"description"`
	DriveType     string          `json:"drive_type"`
	DriveLabel    string          `json:"drive_label"`
	ShareURL      string          `json:"share_url"`
	Passcode      string          `json:"passcode"`
	FileSizeBytes int64           `json:"file_size_bytes"`
	SizeLabel     string          `json:"size_label"`
	QualityTags   []string        `json:"quality_tags"`
	Source        string          `json:"source"`
	SourceDisplay string          `json:"source_display"`
	PosterURL     string          `json:"poster_url"`
	CheckStatus   string          `json:"check_status"`
	CheckSummary  string          `json:"check_summary"`
	CheckedAt     int64           `json:"checked_at"`
	FileTree      json.RawMessage `json:"file_tree,omitempty"`
	PublishedAt   string          `json:"published_at"`
	Clicks        int64           `json:"clicks"`
	UpdatedAt     int64           `json:"updated_at"`

	// 检索上下文计算字段
	Score      int    `json:"score,omitempty"`
	MatchLevel string `json:"match_level,omitempty"` // "primary" 或 "mention"
	Saved      bool   `json:"saved,omitempty"`
}

type WatchlistItem struct {
	MediaID        string   `json:"media_id"`
	Source         string   `json:"source"`
	MediaType      string   `json:"media_type"`
	Title          string   `json:"title"`
	OriginalTitle  string   `json:"original_title,omitempty"`
	Aliases        []string `json:"aliases,omitempty"`
	Year           string   `json:"year"`
	Rating         float64  `json:"rating"`
	PosterURL      string   `json:"poster_url"`
	Subtitle       string   `json:"subtitle"`
	Status         string   `json:"status"` // want | watching | watched
	Note           string   `json:"note"`
	WatchedAt      string   `json:"watched_at,omitempty"`      // 观影日期 YYYY-MM-DD
	PersonalRating float64  `json:"personal_rating,omitempty"` // 个人星级 0~5（0 为未评）
	Genres         []string `json:"genres,omitempty"`
	Regions        []string `json:"regions,omitempty"`
	UpdatedAt      int64    `json:"updated_at"`
}

type MonthlyStat struct {
	Month string `json:"month"` // YYYY-MM
	Label string `json:"label"` // "1月" ~ "12月"
	Count int    `json:"count"`
}

type BucketStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type WatchStats struct {
	SelectedYear      string          `json:"selected_year"`
	AvailableYears    []string        `json:"available_years"`
	TotalWatched      int             `json:"total_watched"`
	PeriodWatched     int             `json:"period_watched"`
	ThisYearWatched   int             `json:"this_year_watched"`
	ThisMonthWatched  int             `json:"this_month_watched"`
	MovieWatched      int             `json:"movie_watched"`
	TVWatched         int             `json:"tv_watched"`
	WantCount         int             `json:"want_count"`
	WatchingCount     int             `json:"watching_count"`
	SavedCount        int             `json:"saved_count"`
	WishCount         int             `json:"wish_count"`
	AvgDoubanRating   float64         `json:"avg_douban_rating"`
	AvgPersonalRating float64         `json:"avg_personal_rating"`
	PersonalRatedCnt  int             `json:"personal_rated_count"`
	MonthlyCounts     []MonthlyStat   `json:"monthly_counts"`
	TopGenres         []BucketStat    `json:"top_genres"`
	TopRegions        []BucketStat    `json:"top_regions"`
	ReleaseDecades    []BucketStat    `json:"release_decades"`
	Timeline          []WatchlistItem `json:"timeline"`
}

type SavedResource struct {
	ResourceID string    `json:"resource_id"`
	Resource   *Resource `json:"resource,omitempty"`
	Tags       []string  `json:"tags"`
	Note       string    `json:"note"`
	UpdatedAt  int64     `json:"updated_at"`
}

type SearchHistoryItem struct {
	Keyword         string `json:"keyword"`
	Count           int64  `json:"count"`
	LastResultCount int    `json:"last_result_count"`
	UpdatedAt       int64  `json:"updated_at"`
}

type WishItem struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Note      string `json:"note"`
	Status    string `json:"status"` // pending | found
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type BackupBundle struct {
	App            string              `json:"app"`
	Version        int                 `json:"version"`
	ExportedAt     int64               `json:"exported_at"`
	Watchlist      []WatchlistItem     `json:"watchlist"`
	SavedResources []SavedResource     `json:"saved_resources"`
	WishRequests   []WishItem          `json:"wish_requests"`
	SearchHistory  []SearchHistoryItem `json:"search_history"`
}

func ResourceIDFromCanonical(canonicalKey string) string {
	sum := sha256.Sum256([]byte(canonicalKey))
	return hex.EncodeToString(sum[:10])
}

func DriveLabel(driveType string) string {
	switch strings.ToLower(strings.TrimSpace(driveType)) {
	case "baidu":
		return "百度网盘"
	case "quark":
		return "夸克网盘"
	case "aliyun":
		return "阿里云盘"
	case "123":
		return "123云盘"
	case "xunlei":
		return "迅雷云盘"
	case "tianyi":
		return "天翼云盘"
	case "uc":
		return "UC网盘"
	case "115":
		return "115网盘"
	case "mobile":
		return "移动云盘"
	case "pikpak":
		return "PikPak"
	case "magnet":
		return "磁力链接"
	case "ed2k":
		return "电驴链接"
	default:
		return "网盘链接"
	}
}

// FriendlySourceLabel 将内部源标识转换为面向用户的直白来源名称，绝不暴露内部模块代号。
func FriendlySourceLabel(src string) string {
	s := strings.TrimSpace(src)
	if s == "" {
		return "聚合频道"
	}
	s = strings.TrimPrefix(s, "pansou:")
	if strings.HasPrefix(s, "tg:") {
		ch := strings.TrimPrefix(s, "tg:")
		ch = strings.TrimPrefix(ch, "@")
		if ch != "" {
			return "@" + ch
		}
		return "公开频道"
	}
	if strings.HasPrefix(s, "plugin:") {
		p := strings.TrimPrefix(s, "plugin:")
		if p != "" {
			return "资源站 · " + p
		}
		return "影视资源站"
	}
	if strings.HasPrefix(s, "webhook:") {
		w := strings.TrimPrefix(s, "webhook:")
		if w != "" {
			return "自定义源 · " + w
		}
		return "自定义源"
	}
	if strings.HasPrefix(s, "@") {
		return s
	}
	return s
}

// StripImageProxyURL 入库与导出备份时自动剥离本地图片代理前缀，只保留干净的上游原始 https:// 地址。
func StripImageProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for i := 0; i < 3; i++ {
		idx := strings.Index(trimmed, "/api/v1/image-proxy?")
		if idx < 0 {
			break
		}
		qPart := trimmed[idx+len("/api/v1/image-proxy?"):]
		vals, err := url.ParseQuery(qPart)
		if err != nil {
			break
		}
		inner := strings.TrimSpace(vals.Get("url"))
		if inner == "" {
			break
		}
		trimmed = inner
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return trimmed
}

// IsSafeShareURL 严格拦截 javascript:/data:/vbscript: 等危险伪协议，仅放行 http/https/magnet/ed2k。
func IsSafeShareURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t") {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "magnet:?") || strings.HasPrefix(lower, "ed2k://") {
		return true
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return false
	}
	sc := strings.ToLower(u.Scheme)
	return sc == "http" || sc == "https"
}
