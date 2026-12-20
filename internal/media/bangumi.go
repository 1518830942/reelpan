package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	bgmCalendarCacheTTL = 2 * time.Hour
	bgmDetailCacheTTL   = 24 * time.Hour
	bgmUserAgent        = "reelpan/1.0 (https://github.com/1518830942/reelpan)"
)

// bgmRatingCount 兼容 Bangumi API 真实返回的 {"1":2,"10":45,...} 分档对象与整数形态，绝不因类型不匹配崩溃。
type bgmRatingCount int

func (c *bgmRatingCount) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = 0
		return nil
	}
	if trimmed[0] == '{' {
		var buckets map[string]float64
		if err := json.Unmarshal(trimmed, &buckets); err != nil {
			*c = 0
			return nil
		}
		sum := 0
		for _, v := range buckets {
			if v > 0 {
				sum += int(v)
			}
		}
		*c = bgmRatingCount(sum)
		return nil
	}
	var num float64
	if err := json.Unmarshal(trimmed, &num); err == nil {
		if num > 0 {
			*c = bgmRatingCount(int(num))
		} else {
			*c = 0
		}
		return nil
	}
	*c = 0
	return nil
}

type bgmRating struct {
	Total int            `json:"total"`
	Score float64        `json:"score"`
	Count bgmRatingCount `json:"count"`
}

func (r bgmRating) totalCount() int {
	if int(r.Count) > r.Total {
		return int(r.Count)
	}
	return r.Total
}

type bgmImages struct {
	Large  string `json:"large"`
	Common string `json:"common"`
	Medium string `json:"medium"`
	Small  string `json:"small"`
}

func (img bgmImages) bestPoster() string {
	for _, cand := range []string{img.Large, img.Common, img.Medium, img.Small} {
		if clean := cleanPosterURL(cand); clean != "" {
			return clean
		}
	}
	return ""
}

type bgmWeekday struct {
	ID int    `json:"id"`
	CN string `json:"cn"`
	EN string `json:"en"`
}

type bgmCalendarItem struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	NameCN     string    `json:"name_cn"`
	Summary    string    `json:"summary"`
	AirDate    string    `json:"air_date"`
	AirWeekday int       `json:"air_weekday"`
	Rating     bgmRating `json:"rating"`
	Images     bgmImages `json:"images"`
}

type bgmCalendarDay struct {
	Weekday bgmWeekday        `json:"weekday"`
	Items   []bgmCalendarItem `json:"items"`
}

type bgmTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type bgmInfoboxKV struct {
	K string `json:"k"`
	V string `json:"v"`
}

type bgmInfoboxItem struct {
	Key    string
	Values []string
}

func (it *bgmInfoboxItem) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	it.Key = strings.TrimSpace(raw.Key)
	valBytes := bytes.TrimSpace(raw.Value)
	if len(valBytes) == 0 || bytes.Equal(valBytes, []byte("null")) {
		return nil
	}
	if valBytes[0] == '"' {
		var s string
		if json.Unmarshal(valBytes, &s) == nil && strings.TrimSpace(s) != "" {
			it.Values = []string{strings.TrimSpace(s)}
		}
		return nil
	}
	if valBytes[0] == '[' {
		var arr []bgmInfoboxKV
		if json.Unmarshal(valBytes, &arr) == nil {
			for _, elem := range arr {
				if v := strings.TrimSpace(elem.V); v != "" {
					it.Values = append(it.Values, v)
				}
			}
			return nil
		}
		var strArr []string
		if json.Unmarshal(valBytes, &strArr) == nil {
			for _, s := range strArr {
				if v := strings.TrimSpace(s); v != "" {
					it.Values = append(it.Values, v)
				}
			}
		}
	}
	return nil
}

type bgmLegacyPerson struct {
	Name   string   `json:"name"`
	NameCN string   `json:"name_cn"`
	Jobs   []string `json:"jobs"`
}

type bgmLegacyCharacter struct {
	Name   string            `json:"name"`
	NameCN string            `json:"name_cn"`
	Actors []bgmLegacyPerson `json:"actors"`
}

type bgmSubjectDetail struct {
	ID            int                  `json:"id"`
	Name          string               `json:"name"`
	NameCN        string               `json:"name_cn"`
	Summary       string               `json:"summary"`
	Date          string               `json:"date"`
	AirDate       string               `json:"air_date"`
	Eps           int                  `json:"eps"`
	EpsCount      int                  `json:"eps_count"`
	TotalEpisodes int                  `json:"total_episodes"`
	Platform      string               `json:"platform"`
	Rating        bgmRating            `json:"rating"`
	Images        bgmImages            `json:"images"`
	Tags          []bgmTag             `json:"tags"`
	MetaTags      []string             `json:"meta_tags"`
	Infobox       []bgmInfoboxItem     `json:"infobox"`
	Staff         []bgmLegacyPerson    `json:"staff"`
	Crt           []bgmLegacyCharacter `json:"crt"`
}

var bgmTagToWeekday = map[string]int{
	"全部": 0,
	"周一": 1,
	"周二": 2,
	"周三": 3,
	"周四": 4,
	"周五": 5,
	"周六": 6,
	"周日": 7,
}

var bgmWeekdayBadge = map[int]string{
	1: "周一",
	2: "周二",
	3: "周三",
	4: "周四",
	5: "周五",
	6: "周六",
	7: "周日",
}

func (s *Service) discoverBangumiCalendar(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	days, err := s.loadBangumiCalendar(ctx, p.Refresh)
	if err != nil {
		return DiscoverPage{}, err
	}

	targetDay := bgmTagToWeekday[tag]
	allCards := make([]MediaCard, 0, 128)
	seen := make(map[int]struct{}, 128)

	for _, day := range days {
		dayID := day.Weekday.ID
		if targetDay > 0 && dayID != targetDay {
			continue
		}
		for _, item := range day.Items {
			if item.ID <= 0 {
				continue
			}
			if _, dup := seen[item.ID]; dup {
				continue
			}
			seen[item.ID] = struct{}{}

			title := strings.TrimSpace(item.NameCN)
			orig := strings.TrimSpace(item.Name)
			if title == "" {
				title = orig
				orig = ""
			} else if orig == title {
				orig = ""
			}
			if title == "" {
				continue
			}

			var aliases []string
			if orig != "" {
				aliases = []string{orig}
			}
			wd := dayID
			if wd <= 0 {
				wd = item.AirWeekday
			}
			badge := bgmWeekdayBadge[wd]
			year := extractYear(item.AirDate)
			subParts := make([]string, 0, 3)
			if badge != "" {
				subParts = append(subParts, badge+"更新")
			}
			if item.AirDate != "" {
				subParts = append(subParts, item.AirDate+"首播")
			}
			if orig != "" {
				subParts = append(subParts, orig)
			}

			allCards = append(allCards, MediaCard{
				ID:            strconv.Itoa(item.ID),
				Source:        "bangumi",
				MediaType:     "anime",
				Title:         title,
				OriginalTitle: orig,
				Aliases:       aliases,
				Year:          year,
				Rating:        item.Rating.Score,
				RatingCount:   item.Rating.totalCount(),
				PosterURL:     item.Images.bestPoster(),
				Subtitle:      strings.Join(subParts, " / "),
				Genres:        []string{"动画"},
				Badge:         badge,
			})
		}
	}

	total := len(allCards)
	start := p.Start
	if start < 0 {
		start = 0
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	// 严格钳位 Start，彻底杜绝切片越界 panic
	if start >= total {
		return DiscoverPage{
			Main:      "bangumi_calendar",
			Tag:       tag,
			Items:     []MediaCard{},
			Start:     start,
			NextStart: total,
			HasMore:   false,
			Total:     total,
		}, nil
	}

	maxScan := limit
	if p.HideUnrated {
		maxScan = limit * 4
	}
	items := make([]MediaCard, 0, limit)
	cursor := start
	scanned := 0
	for cursor < total && len(items) < limit && scanned < maxScan {
		card := allCards[cursor]
		cursor++
		scanned++
		if p.HideUnrated && card.Rating <= 0 {
			continue
		}
		items = append(items, card)
	}

	return DiscoverPage{
		Main:      "bangumi_calendar",
		Tag:       tag,
		Items:     items,
		Start:     start,
		NextStart: cursor,
		HasMore:   cursor < total,
		Total:     total,
	}, nil
}

func (s *Service) loadBangumiCalendar(ctx context.Context, refresh bool) ([]bgmCalendarDay, error) {
	cacheKey := "media:bgm:calendar:v1"
	if !refresh && s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var days []bgmCalendarDay
			if err := json.Unmarshal(cached, &days); err == nil && len(days) > 0 {
				return days, nil
			}
		}
	}

	targetURL := strings.TrimRight(s.bangumiBase, "/") + "/calendar"
	raw, err := s.fetchRawWithFlight(ctx, "bgm:cal", func() ([]byte, error) {
		return s.doGET(ctx, s.splitDoer, targetURL, map[string]string{
			"User-Agent": bgmUserAgent,
			"Accept":     "application/json",
		})
	})
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		// 上游返回了错误对象或 HTML，绝不写入缓存
		_ = checkUpstreamErrorObject(raw)
		return nil, errors.New("Bangumi 每日放送返回了非列表异常响应")
	}

	var days []bgmCalendarDay
	if err := json.Unmarshal(trimmed, &days); err != nil {
		return nil, fmt.Errorf("解析 Bangumi 每日放送失败: %w", err)
	}
	if len(days) == 0 {
		return nil, errors.New("Bangumi 每日放送列表为空")
	}

	if s.st != nil {
		_ = s.st.SetCache(cacheKey, trimmed, bgmCalendarCacheTTL)
	}
	return days, nil
}

func (s *Service) fetchBangumiDetail(ctx context.Context, cleanID string) (*MediaDetail, error) {
	cacheKey := "media:detail:bangumi:" + cleanID
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var det MediaDetail
			if err := json.Unmarshal(cached, &det); err == nil && det.ID != "" && det.Title != "" {
				ensureDetailSlices(&det)
				return &det, nil
			}
		}
	}

	base := strings.TrimRight(s.bangumiBase, "/")
	headers := map[string]string{
		"User-Agent": bgmUserAgent,
		"Accept":     "application/json",
	}

	// 优先请求 v0 标准接口，若 404 则平滑回退旧版 /subject/{id}
	v0URL := base + "/v0/subjects/" + cleanID
	raw, err := s.fetchRawWithFlight(ctx, "bgm:det:"+cleanID, func() ([]byte, error) {
		b, err1 := s.doGET(ctx, s.splitDoer, v0URL, headers)
		if err1 == nil {
			return b, nil
		}
		legacyURL := base + "/subject/" + cleanID + "?responseGroup=large"
		b2, err2 := s.doGET(ctx, s.splitDoer, legacyURL, headers)
		if err2 == nil {
			return b2, nil
		}
		return nil, err1
	})
	if err != nil {
		return nil, err
	}

	if err := checkUpstreamErrorObject(raw, "id", "name"); err != nil {
		return nil, err
	}

	var sub bgmSubjectDetail
	if err := json.Unmarshal(raw, &sub); err != nil {
		return nil, fmt.Errorf("解析 Bangumi 条目详情失败: %w", err)
	}
	if sub.ID <= 0 || (strings.TrimSpace(sub.Name) == "" && strings.TrimSpace(sub.NameCN) == "") {
		return nil, errors.New("Bangumi 条目详情数据不完整")
	}

	title := strings.TrimSpace(sub.NameCN)
	orig := strings.TrimSpace(sub.Name)
	if title == "" {
		title = orig
		orig = ""
	} else if orig == title {
		orig = ""
	}

	var rawAliases []string
	if orig != "" {
		rawAliases = append(rawAliases, orig)
	}
	directors := make([]string, 0, 4)
	actors := make([]string, 0, 8)
	var regions []string
	eps := sub.Eps
	if eps <= 0 {
		eps = sub.TotalEpisodes
	}
	if eps <= 0 {
		eps = sub.EpsCount
	}

	for _, info := range sub.Infobox {
		switch info.Key {
		case "中文名":
			if len(info.Values) > 0 && title == sub.Name {
				title = info.Values[0]
				if sub.Name != title {
					orig = sub.Name
				}
			}
		case "别名", "英文名", "罗马字":
			rawAliases = append(rawAliases, info.Values...)
		case "导演", "监督", "総監督", "总导演", "总监督":
			for _, v := range info.Values {
				directors = append(directors, splitMultiSep(v)...)
			}
		case "主演", "声优", "出演":
			for _, v := range info.Values {
				actors = append(actors, splitMultiSep(v)...)
			}
		case "制片国家/地区", "地区", "国家":
			for _, v := range info.Values {
				regions = append(regions, splitMultiSep(v)...)
			}
		case "话数", "集数":
			if eps <= 0 && len(info.Values) > 0 {
				if n, err := strconv.Atoi(strings.TrimSpace(info.Values[0])); err == nil && n > 0 {
					eps = n
				}
			}
		}
	}

	for _, st := range sub.Staff {
		name := strings.TrimSpace(st.NameCN)
		if name == "" {
			name = strings.TrimSpace(st.Name)
		}
		if name == "" {
			continue
		}
		for _, job := range st.Jobs {
			if strings.Contains(job, "导演") || strings.Contains(job, "监督") {
				directors = append(directors, name)
				break
			}
		}
	}
	for _, c := range sub.Crt {
		for _, ac := range c.Actors {
			name := strings.TrimSpace(ac.NameCN)
			if name == "" {
				name = strings.TrimSpace(ac.Name)
			}
			if name != "" {
				actors = append(actors, name)
			}
		}
	}

	genres := make([]string, 0, 6)
	genres = append(genres, sub.MetaTags...)
	if len(sub.Tags) > 0 {
		sortedTags := append([]bgmTag(nil), sub.Tags...)
		sort.Slice(sortedTags, func(i, j int) bool {
			return sortedTags[i].Count > sortedTags[j].Count
		})
		for _, tg := range sortedTags {
			if len([]rune(tg.Name)) >= 2 && len([]rune(tg.Name)) <= 8 {
				genres = append(genres, tg.Name)
			}
			if len(genres) >= 6 {
				break
			}
		}
	}
	if len(genres) == 0 {
		genres = []string{"动画"}
	}

	dateStr := strings.TrimSpace(sub.Date)
	if dateStr == "" {
		dateStr = strings.TrimSpace(sub.AirDate)
	}
	year := extractYear(dateStr)

	subParts := make([]string, 0, 4)
	if dateStr != "" {
		subParts = append(subParts, dateStr)
	}
	if sub.Platform != "" {
		subParts = append(subParts, sub.Platform)
	}
	if eps > 0 {
		subParts = append(subParts, fmt.Sprintf("共%d话", eps))
	}

	det := &MediaDetail{
		MediaCard: MediaCard{
			ID:            cleanID,
			Source:        "bangumi",
			MediaType:     "anime",
			Title:         title,
			OriginalTitle: orig,
			Aliases:       cleanSearchAliases(title, rawAliases...),
			Year:          year,
			Rating:        sub.Rating.Score,
			RatingCount:   sub.Rating.totalCount(),
			PosterURL:     sub.Images.bestPoster(),
			Subtitle:      strings.Join(subParts, " / "),
			Genres:        uniqueStrings(genres),
			Regions:       uniqueStrings(regions),
		},
		Summary:     strings.TrimSpace(sub.Summary),
		Directors:   uniqueStrings(directors),
		Actors:      uniqueStrings(actors),
		Episodes:    eps,
		ExternalURL: "https://bgm.tv/subject/" + cleanID,
	}
	ensureDetailSlices(det)

	if s.st != nil {
		if payload, err := json.Marshal(det); err == nil {
			_ = s.st.SetCache(cacheKey, payload, bgmDetailCacheTTL)
		}
	}
	return det, nil
}
