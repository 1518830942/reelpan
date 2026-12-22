package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	doubanDiscoverTTL = 45 * time.Minute
	doubanDetailTTL   = 24 * time.Hour
	doubanSuggestTTL  = 30 * time.Minute
)

func doubanMobileHeaders() map[string]string {
	return map[string]string{
		"Referer":    "https://m.douban.com/movie/",
		"User-Agent": mobileUserAgent,
		"Accept":     "application/json, text/plain, */*",
	}
}

func doubanWebHeaders() map[string]string {
	return map[string]string{
		"Referer":    "https://movie.douban.com/",
		"User-Agent": mobileUserAgent,
		"Accept":     "application/json, text/plain, */*",
	}
}

type doubanRatingObj struct {
	Value float64 `json:"value"`
	Count int     `json:"count"`
}

type doubanCollectionResp struct {
	Start int                    `json:"start"`
	Count int                    `json:"count"`
	Total int                    `json:"total"`
	Items []doubanCollectionItem `json:"subject_collection_items"`
}

type doubanCollectionItem struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"original_title"`
	Type          string          `json:"type"`
	Subtype       string          `json:"subtype"`
	Year          string          `json:"year"`
	ReleaseDate   string          `json:"release_date"`
	Info          string          `json:"info"`
	CardSubtitle  string          `json:"card_subtitle"`
	RankValue     int             `json:"rank_value"`
	Rating        doubanRatingObj `json:"rating"`
	CoverURL      string          `json:"cover_url"`
	Cover         struct {
		URL string `json:"url"`
	} `json:"cover"`
	Pic struct {
		Large  string `json:"large"`
		Normal string `json:"normal"`
	} `json:"pic"`
}

type doubanRecommendResp struct {
	Start int                   `json:"start"`
	Count int                   `json:"count"`
	Total int                   `json:"total"`
	Items []doubanRecommendItem `json:"items"`
}

type doubanRecommendItem struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Type         string          `json:"type"`
	ListType     string          `json:"list_type"`
	Year         string          `json:"year"`
	CardSubtitle string          `json:"card_subtitle"`
	EpisodesInfo string          `json:"episodes_info"`
	IsNew        bool            `json:"is_new"`
	Rating       doubanRatingObj `json:"rating"`
	CoverURL     string          `json:"cover_url"`
	Pic          struct {
		Large  string `json:"large"`
		Normal string `json:"normal"`
	} `json:"pic"`
}

type doubanDetailResp struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"original_title"`
	Aka           []string        `json:"aka"`
	Year          string          `json:"year"`
	Intro         string          `json:"intro"`
	CardSubtitle  string          `json:"card_subtitle"`
	Type          string          `json:"type"`
	Subtype       string          `json:"subtype"`
	IsTV          bool            `json:"is_tv"`
	IsShow        bool            `json:"is_show"`
	Genres        []string        `json:"genres"`
	Countries     []string        `json:"countries"`
	Durations     []string        `json:"durations"`
	EpisodesCount json.RawMessage `json:"episodes_count"`
	CoverURL      string          `json:"cover_url"`
	Rating        doubanRatingObj `json:"rating"`
	Pic           struct {
		Large  string `json:"large"`
		Normal string `json:"normal"`
	} `json:"pic"`
	Directors []struct {
		Name string `json:"name"`
	} `json:"directors"`
	Actors []struct {
		Name string `json:"name"`
	} `json:"actors"`
}

type doubanWebSuggestItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	SubTitle string `json:"sub_title"`
	Year     string `json:"year"`
	Episode  string `json:"episode"`
	Img      string `json:"img"`
	Type     string `json:"type"`
}

type doubanWeixinSearchResp struct {
	Items []struct {
		Layout     string `json:"layout"`
		TargetType string `json:"target_type"`
		Target     struct {
			ID           string          `json:"id"`
			Title        string          `json:"title"`
			Year         string          `json:"year"`
			CardSubtitle string          `json:"card_subtitle"`
			CoverURL     string          `json:"cover_url"`
			Rating       doubanRatingObj `json:"rating"`
		} `json:"target"`
	} `json:"items"`
}

type doubanSearchSubjectsResp struct {
	Subjects []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Rate  string `json:"rate"`
		Cover string `json:"cover"`
		IsNew bool   `json:"is_new"`
	} `json:"subjects"`
}

type doubanStreamSlot struct {
	valid bool
	card  MediaCard
}

type doubanBatchFetcher func(start, count int) (slots []doubanStreamSlot, total int, err error)

var tvDramaTagCollections = map[string]struct {
	collection string
	mediaType  string
}{
	"综合":  {"tv_hot", "tv"},
	"国产剧": {"tv_domestic", "tv"},
	"欧美剧": {"tv_american", "tv"},
	"日剧":  {"tv_japanese", "tv"},
	"韩剧":  {"tv_korean", "tv"},
	"动画":  {"tv_animation", "anime"},
	"纪录片": {"tv_documentary", "tv"},
}

var tvVarietyTagCollections = map[string]string{
	"综合": "show_hot",
	"国内": "show_domestic",
	"国外": "show_foreign",
}

func (s *Service) discoverDouban(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	hasCustomFilter := hasActiveFilter(p.Genre) || hasActiveFilter(p.Region) || hasActiveFilter(p.Year)
	sortMode := normalizeSort(p.Sort)

	var fetcher doubanBatchFetcher

	switch p.Main {
	case "movie_period_rank":
		return s.discoverMoviePeriodRank(ctx, p, tag)
	case "tv_period_rank":
		return s.discoverTVPeriodRank(ctx, p, tag)
	case "movie_genre_rank":
		return s.discoverMovieGenreRank(ctx, p, tag)
	case "tv_genre_rank":
		return s.discoverTVGenreRank(ctx, p, tag)
	case "movie_showing":
		fetcher = s.makeCollectionFetcher(ctx, "movie_showing", "movie", false, p.Refresh)
	case "movie_top250":
		fetcher = s.makeCollectionFetcher(ctx, "movie_top250", "movie", true, p.Refresh)
	case "movie_weekly":
		fetcher = s.makeCollectionFetcher(ctx, "movie_weekly_best", "movie", true, p.Refresh)

	case "movie_hot":
		if tag == "全部" && !hasCustomFilter && (sortMode == "" || sortMode == "T") {
			fetcher = s.makeCollectionFetcher(ctx, "movie_hot_gaia", "movie", false, p.Refresh)
		} else {
			if sortMode == "" {
				sortMode = "T"
			}
			fetcher = s.makeMovieRecommendFetcher(ctx, "", tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)
		}

	case "movie_latest":
		if tag == "全部" && !hasCustomFilter && (sortMode == "" || sortMode == "R" || sortMode == "T") {
			fetcher = s.makeCollectionFetcher(ctx, "movie_latest", "movie", false, p.Refresh)
		} else {
			if sortMode == "" {
				sortMode = "R"
			}
			fetcher = s.makeMovieRecommendFetcher(ctx, "", tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)
		}

	case "movie_top":
		if tag == "全部" && !hasCustomFilter && (sortMode == "" || sortMode == "S" || sortMode == "T") {
			fetcher = s.makeCollectionFetcher(ctx, "movie_high_score", "movie", false, p.Refresh)
		} else {
			if sortMode == "" {
				sortMode = "S"
			}
			fetcher = s.makeMovieRecommendFetcher(ctx, "高分", tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)
		}

	case "movie_underrated":
		if sortMode == "" {
			sortMode = "T"
		}
		fetcher = s.makeMovieRecommendFetcher(ctx, "冷门佳片", tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)

	case "tv_drama":
		colCfg, ok := tvDramaTagCollections[tag]
		if !ok {
			colCfg = tvDramaTagCollections["综合"]
		}
		if !hasCustomFilter && (sortMode == "" || sortMode == "T") {
			fetcher = s.makeCollectionFetcher(ctx, colCfg.collection, colCfg.mediaType, false, p.Refresh)
		} else {
			if sortMode == "" {
				sortMode = "T"
			}
			fetcher = s.makeTVRecommendFetcher(ctx, false, tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)
		}

	case "tv_variety":
		colID, ok := tvVarietyTagCollections[tag]
		if !ok {
			colID = "show_hot"
		}
		if !hasCustomFilter && (sortMode == "" || sortMode == "T") {
			fetcher = s.makeCollectionFetcher(ctx, colID, "variety", false, p.Refresh)
		} else {
			if sortMode == "" {
				sortMode = "T"
			}
			fetcher = s.makeTVRecommendFetcher(ctx, true, tag, p.Genre, p.Region, p.Year, sortMode, p.Refresh)
		}

	default:
		return DiscoverPage{}, ErrUnsupportedCategory
	}

	return paginateDoubanStream(p, tag, fetcher)
}

func paginateDoubanStream(p DiscoverParams, tag string, fetcher doubanBatchFetcher) (DiscoverPage, error) {
	start := p.Start
	if start < 0 {
		start = 0
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 60 {
		limit = 60
	}

	maxProbes := 1
	if p.HideUnrated {
		maxProbes = 4
	}

	items := make([]MediaCard, 0, limit)
	cursor := start
	upstreamTotal := 0
	exhausted := false

	for probe := 0; probe < maxProbes && len(items) < limit; probe++ {
		slots, total, err := fetcher(cursor, limit)
		if err != nil {
			if len(items) > 0 {
				// 已在前面批次拿到有效数据，优雅返回当前已凑到的结果
				break
			}
			return DiscoverPage{}, err
		}
		if total > 0 {
			upstreamTotal = total
		}
		if len(slots) == 0 {
			exhausted = true
			break
		}

		stoppedMidBatch := false
		for i, slot := range slots {
			cursor++
			if !slot.valid {
				continue
			}
			if p.HideUnrated && slot.card.Rating <= 0 {
				continue
			}
			items = append(items, slot.card)
			if len(items) >= limit {
				if i < len(slots)-1 {
					stoppedMidBatch = true
				}
				break
			}
		}

		if upstreamTotal > 0 && cursor >= upstreamTotal {
			exhausted = true
			break
		}
		if !stoppedMidBatch && len(slots) < limit {
			exhausted = true
			break
		}
	}

	hasMore := !exhausted && cursor > start
	if upstreamTotal > 0 && cursor >= upstreamTotal {
		hasMore = false
	}

	return DiscoverPage{
		Main:      p.Main,
		Tag:       tag,
		Items:     items,
		Start:     start,
		NextStart: cursor,
		HasMore:   hasMore,
		Total:     upstreamTotal,
	}, nil
}

func (s *Service) makeCollectionFetcher(ctx context.Context, collectionID, defaultMediaType string, withRankBadge, refresh bool) doubanBatchFetcher {
	return func(start, count int) ([]doubanStreamSlot, int, error) {
		cacheKey := fmt.Sprintf("media:db:col:%s:%d:%d", collectionID, start, count)
		var raw []byte
		if !refresh && s.st != nil {
			if cached, ok := s.st.GetCache(cacheKey); ok {
				raw = cached
			}
		}
		if len(raw) == 0 {
			u := fmt.Sprintf("%s/rexxar/api/v2/subject_collection/%s/items?start=%d&count=%d",
				strings.TrimRight(s.doubanMobileBase, "/"), url.PathEscape(collectionID), start, count)
			fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
				return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
			})
			if err != nil {
				return nil, 0, err
			}
			if err := checkUpstreamErrorObject(fetched, "subject_collection_items"); err != nil {
				return nil, 0, err
			}
			raw = fetched
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
			}
		}

		var parsed doubanCollectionResp
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, 0, fmt.Errorf("解析豆瓣榜单 %s 失败: %w", collectionID, err)
		}

		slots := make([]doubanStreamSlot, 0, len(parsed.Items))
		for idx, it := range parsed.Items {
			id := strings.TrimSpace(it.ID)
			title := strings.TrimSpace(it.Title)
			if id == "" || title == "" {
				slots = append(slots, doubanStreamSlot{valid: false})
				continue
			}

			poster := cleanPosterURL(firstNonEmpty(it.Pic.Large, it.Cover.URL, it.CoverURL, it.Pic.Normal))
			subtitle := strings.TrimSpace(firstNonEmpty(it.CardSubtitle, it.Info))
			year, regions, genres := parseDoubanCardSubtitle(subtitle, it.Year)

			badge := ""
			if withRankBadge {
				rk := it.RankValue
				if rk <= 0 {
					rk = start + idx + 1
				}
				badge = fmt.Sprintf("TOP %d", rk)
			}

			mt := defaultMediaType
			if mt == "" {
				mt = "movie"
			}

			slots = append(slots, doubanStreamSlot{
				valid: true,
				card: MediaCard{
					ID:            id,
					Source:        "douban",
					MediaType:     mt,
					Title:         title,
					OriginalTitle: strings.TrimSpace(it.OriginalTitle),
					Year:          year,
					Rating:        it.Rating.Value,
					RatingCount:   it.Rating.Count,
					PosterURL:     poster,
					Subtitle:      subtitle,
					Genres:        genres,
					Regions:       regions,
					Badge:         badge,
				},
			})
		}
		return slots, parsed.Total, nil
	}
}

func (s *Service) makeMovieRecommendFetcher(ctx context.Context, presetTag, subTag, genre, region, year, sortMode string, refresh bool) doubanBatchFetcher {
	effRegion := strings.TrimSpace(region)
	if !hasActiveFilter(effRegion) && hasActiveFilter(subTag) {
		effRegion = strings.TrimSpace(subTag)
	}

	selectedCat := make(map[string]string, 2)
	var tagParts []string
	if presetTag != "" {
		tagParts = append(tagParts, presetTag)
	}
	if hasActiveFilter(genre) {
		g := strings.TrimSpace(genre)
		selectedCat["类型"] = g
		tagParts = append(tagParts, g)
	}
	if hasActiveFilter(effRegion) {
		selectedCat["地区"] = effRegion
		tagParts = append(tagParts, effRegion)
	}
	if hasActiveFilter(year) {
		tagParts = append(tagParts, strings.TrimSpace(year))
	}
	tagParts = uniqueStrings(tagParts)
	catJSON, _ := json.Marshal(selectedCat)
	tagsJoined := strings.Join(tagParts, ",")

	return func(start, count int) ([]doubanStreamSlot, int, error) {
		cacheKey := fmt.Sprintf("media:db:mrec:%s:%s:%s:%d:%d", string(catJSON), tagsJoined, sortMode, start, count)
		var raw []byte
		if !refresh && s.st != nil {
			if cached, ok := s.st.GetCache(cacheKey); ok {
				raw = cached
			}
		}
		if len(raw) == 0 {
			q := url.Values{}
			q.Set("refresh", "0")
			q.Set("start", strconv.Itoa(start))
			q.Set("count", strconv.Itoa(count))
			q.Set("selected_categories", string(catJSON))
			q.Set("uncollect", "false")
			q.Set("tags", tagsJoined)
			if sortMode != "" {
				q.Set("sort", sortMode)
			}
			u := strings.TrimRight(s.doubanMobileBase, "/") + "/rexxar/api/v2/movie/recommend?" + q.Encode()
			fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
				return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
			})
			if err != nil {
				// 若冷门佳片在 Rexxar 偶发受阻，平滑降级到经典 search_subjects 接口
				if presetTag == "冷门佳片" {
					return s.fetchClassicSearchSubjects(ctx, "movie", "冷门佳片", start, count, refresh)
				}
				return nil, 0, err
			}
			if err := checkUpstreamErrorObject(fetched, "items"); err != nil {
				if presetTag == "冷门佳片" {
					return s.fetchClassicSearchSubjects(ctx, "movie", "冷门佳片", start, count, refresh)
				}
				return nil, 0, err
			}
			raw = fetched
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
			}
		}

		return parseDoubanRecommendSlots(raw, "movie")
	}
}

func (s *Service) makeTVRecommendFetcher(ctx context.Context, isVariety bool, subTag, genre, region, year, sortMode string, refresh bool) doubanBatchFetcher {
	effRegion := strings.TrimSpace(region)
	effGenre := strings.TrimSpace(genre)
	defaultMediaType := "tv"

	var tagParts []string
	selectedCat := make(map[string]string, 3)

	if isVariety {
		defaultMediaType = "variety"
		selectedCat["类型"] = "综艺"
		if hasActiveFilter(effGenre) {
			selectedCat["形式"] = effGenre
			tagParts = append(tagParts, effGenre)
		} else {
			tagParts = append(tagParts, "综艺")
		}
		if !hasActiveFilter(effRegion) {
			switch subTag {
			case "国内":
				effRegion = "华语"
			case "国外":
				effRegion = "国外"
			}
		}
	} else {
		selectedCat["类型"] = "电视剧"
		switch subTag {
		case "国产剧":
			if !hasActiveFilter(effRegion) {
				effRegion = "中国大陆"
			}
		case "欧美剧":
			if !hasActiveFilter(effRegion) {
				effRegion = "欧美"
			}
		case "日剧":
			if !hasActiveFilter(effRegion) {
				effRegion = "日本"
			}
		case "韩剧":
			if !hasActiveFilter(effRegion) {
				effRegion = "韩国"
			}
		case "动画":
			defaultMediaType = "anime"
			if !hasActiveFilter(effGenre) {
				effGenre = "动画"
			}
		case "纪录片":
			tagParts = append(tagParts, "纪录片")
		}
		if hasActiveFilter(effGenre) {
			selectedCat["形式"] = effGenre
			tagParts = append(tagParts, effGenre)
		}
	}

	if hasActiveFilter(effRegion) {
		selectedCat["地区"] = effRegion
		tagParts = append(tagParts, effRegion)
	}
	if hasActiveFilter(year) {
		tagParts = append(tagParts, strings.TrimSpace(year))
	}
	tagParts = uniqueStrings(tagParts)
	catJSON, _ := json.Marshal(selectedCat)
	tagsJoined := strings.Join(tagParts, ",")

	return func(start, count int) ([]doubanStreamSlot, int, error) {
		cacheKey := fmt.Sprintf("media:db:tvrec:%s:%s:%s:%d:%d", string(catJSON), tagsJoined, sortMode, start, count)
		var raw []byte
		if !refresh && s.st != nil {
			if cached, ok := s.st.GetCache(cacheKey); ok {
				raw = cached
			}
		}
		if len(raw) == 0 {
			q := url.Values{}
			q.Set("refresh", "0")
			q.Set("start", strconv.Itoa(start))
			q.Set("count", strconv.Itoa(count))
			q.Set("selected_categories", string(catJSON))
			q.Set("uncollect", "false")
			q.Set("tags", tagsJoined)
			if sortMode != "" {
				q.Set("sort", sortMode)
			}
			u := strings.TrimRight(s.doubanMobileBase, "/") + "/rexxar/api/v2/tv/recommend?" + q.Encode()
			fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
				return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
			})
			if err != nil {
				return nil, 0, err
			}
			if err := checkUpstreamErrorObject(fetched, "items"); err != nil {
				return nil, 0, err
			}
			raw = fetched
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
			}
		}

		return parseDoubanRecommendSlots(raw, defaultMediaType)
	}
}

func parseDoubanRecommendSlots(raw []byte, defaultMediaType string) ([]doubanStreamSlot, int, error) {
	var parsed doubanRecommendResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, 0, fmt.Errorf("解析豆瓣推荐列表失败: %w", err)
	}

	slots := make([]doubanStreamSlot, 0, len(parsed.Items))
	for _, it := range parsed.Items {
		// 过滤穿插在豆瓣推荐流里的片单卡片（playlist / ugc_doulist）及非影视项
		if it.Type == "playlist" || it.Type == "ad" || it.ListType != "" {
			slots = append(slots, doubanStreamSlot{valid: false})
			continue
		}
		id := strings.TrimSpace(it.ID)
		title := strings.TrimSpace(it.Title)
		if id == "" || title == "" {
			slots = append(slots, doubanStreamSlot{valid: false})
			continue
		}

		poster := cleanPosterURL(firstNonEmpty(it.Pic.Large, it.CoverURL, it.Pic.Normal))
		subtitle := strings.TrimSpace(it.CardSubtitle)
		year, regions, genres := parseDoubanCardSubtitle(subtitle, it.Year)

		badge := ""
		if it.EpisodesInfo != "" {
			badge = it.EpisodesInfo
		} else if it.IsNew {
			badge = "新片"
		}

		slots = append(slots, doubanStreamSlot{
			valid: true,
			card: MediaCard{
				ID:          id,
				Source:      "douban",
				MediaType:   defaultMediaType,
				Title:       title,
				Year:        year,
				Rating:      it.Rating.Value,
				RatingCount: it.Rating.Count,
				PosterURL:   poster,
				Subtitle:    subtitle,
				Genres:      genres,
				Regions:     regions,
				Badge:       badge,
			},
		})
	}
	return slots, parsed.Total, nil
}

func (s *Service) fetchClassicSearchSubjects(ctx context.Context, mediaType, tag string, start, count int, refresh bool) ([]doubanStreamSlot, int, error) {
	cacheKey := fmt.Sprintf("media:db:classic:%s:%s:%d:%d", mediaType, tag, start, count)
	var raw []byte
	if !refresh && s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			raw = cached
		}
	}
	if len(raw) == 0 {
		q := url.Values{}
		q.Set("type", mediaType)
		q.Set("tag", tag)
		q.Set("page_limit", strconv.Itoa(count))
		q.Set("page_start", strconv.Itoa(start))
		u := strings.TrimRight(s.doubanWebBase, "/") + "/j/search_subjects?" + q.Encode()
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, doubanWebHeaders())
		})
		if err != nil {
			return nil, 0, err
		}
		if err := checkUpstreamErrorObject(fetched, "subjects"); err != nil {
			return nil, 0, err
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
		}
	}

	var parsed doubanSearchSubjectsResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, 0, err
	}
	slots := make([]doubanStreamSlot, 0, len(parsed.Subjects))
	for _, sub := range parsed.Subjects {
		id := strings.TrimSpace(sub.ID)
		title := strings.TrimSpace(sub.Title)
		if id == "" || title == "" {
			slots = append(slots, doubanStreamSlot{valid: false})
			continue
		}
		rate, _ := strconv.ParseFloat(strings.TrimSpace(sub.Rate), 64)
		badge := ""
		if sub.IsNew {
			badge = "新片"
		}
		slots = append(slots, doubanStreamSlot{
			valid: true,
			card: MediaCard{
				ID:        id,
				Source:    "douban",
				MediaType: mediaType,
				Title:     title,
				Rating:    rate,
				PosterURL: cleanPosterURL(sub.Cover),
				Badge:     badge,
			},
		})
	}
	return slots, 0, nil
}

func (s *Service) fetchDoubanDetail(ctx context.Context, hintMediaType, cleanID string) (*MediaDetail, error) {
	cacheKey := "media:detail:douban:" + cleanID
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var det MediaDetail
			if err := json.Unmarshal(cached, &det); err == nil && det.ID != "" && det.Title != "" {
				ensureDetailSlices(&det)
				return &det, nil
			}
		}
	}

	base := strings.TrimRight(s.doubanMobileBase, "/")
	endpoints := []string{
		base + "/rexxar/api/v2/movie/" + cleanID,
		base + "/rexxar/api/v2/tv/" + cleanID,
	}
	if hintMediaType == "tv" || hintMediaType == "variety" || hintMediaType == "anime" {
		endpoints[0], endpoints[1] = endpoints[1], endpoints[0]
	}

	raw, err := s.fetchRawWithFlight(ctx, "db:det:"+cleanID, func() ([]byte, error) {
		b1, err1 := s.doGET(ctx, s.directDoer, endpoints[0], doubanMobileHeaders())
		if err1 == nil && checkUpstreamErrorObject(b1, "id", "title") == nil {
			return b1, nil
		}
		b2, err2 := s.doGET(ctx, s.directDoer, endpoints[1], doubanMobileHeaders())
		if err2 == nil && checkUpstreamErrorObject(b2, "id", "title") == nil {
			return b2, nil
		}
		if err1 != nil {
			return nil, err1
		}
		return b1, nil
	})
	if err != nil {
		return nil, err
	}

	if err := checkUpstreamErrorObject(raw, "id", "title"); err != nil {
		return nil, err
	}

	var d doubanDetailResp
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("解析豆瓣详情失败: %w", err)
	}
	title := strings.TrimSpace(d.Title)
	if strings.TrimSpace(d.ID) == "" || title == "" {
		return nil, errors.New("豆瓣条目详情为空")
	}

	orig := strings.TrimSpace(d.OriginalTitle)
	if orig == title {
		orig = ""
	}
	rawAliases := make([]string, 0, len(d.Aka)+1)
	if orig != "" {
		rawAliases = append(rawAliases, orig)
	}
	rawAliases = append(rawAliases, d.Aka...)

	mediaType := resolveDoubanMediaType(hintMediaType, d.IsShow, d.IsTV, d.Subtype, d.Type, d.Genres)

	directors := make([]string, 0, len(d.Directors))
	for _, dir := range d.Directors {
		if n := strings.TrimSpace(dir.Name); n != "" {
			directors = append(directors, n)
		}
	}
	actors := make([]string, 0, len(d.Actors))
	for _, act := range d.Actors {
		if n := strings.TrimSpace(act.Name); n != "" {
			actors = append(actors, n)
			if len(actors) >= 15 {
				break
			}
		}
	}

	episodes := parseFlexibleInt(d.EpisodesCount)
	poster := cleanPosterURL(firstNonEmpty(d.Pic.Large, d.CoverURL, d.Pic.Normal))
	year := strings.TrimSpace(d.Year)
	if year == "" {
		year = extractYear(d.CardSubtitle)
	}

	det := &MediaDetail{
		MediaCard: MediaCard{
			ID:            cleanID,
			Source:        "douban",
			MediaType:     mediaType,
			Title:         title,
			OriginalTitle: orig,
			Aliases:       cleanSearchAliases(title, rawAliases...),
			Year:          year,
			Rating:        d.Rating.Value,
			RatingCount:   d.Rating.Count,
			PosterURL:     poster,
			Subtitle:      strings.TrimSpace(d.CardSubtitle),
			Genres:        uniqueStrings(d.Genres),
			Regions:       uniqueStrings(d.Countries),
		},
		Summary:     strings.TrimSpace(d.Intro),
		Directors:   uniqueStrings(directors),
		Actors:      uniqueStrings(actors),
		Duration:    strings.Join(uniqueStrings(d.Durations), " / "),
		Episodes:    episodes,
		ExternalURL: "https://movie.douban.com/subject/" + cleanID + "/",
	}
	ensureDetailSlices(det)

	if s.st != nil {
		if payload, err := json.Marshal(det); err == nil {
			_ = s.st.SetCache(cacheKey, payload, doubanDetailTTL)
		}
	}
	return det, nil
}

func (s *Service) suggestDouban(ctx context.Context, query string, limit int) ([]SuggestItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	items, err := s.suggestDoubanWeb(ctx, q, limit)
	if err == nil && len(items) > 0 {
		return items, nil
	}
	wxItems, wxErr := s.suggestDoubanWeixin(ctx, q, limit)
	if len(wxItems) > 0 {
		return wxItems, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, wxErr
}

func (s *Service) suggestDoubanWeb(ctx context.Context, q string, limit int) ([]SuggestItem, error) {
	cacheKey := "media:suggest:dbweb:" + strings.ToLower(q)
	var raw []byte
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			raw = cached
		}
	}
	if len(raw) == 0 {
		u := strings.TrimRight(s.doubanWebBase, "/") + "/j/subject_suggest?q=" + url.QueryEscape(q)
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, doubanWebHeaders())
		})
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(fetched)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			return nil, errors.New("豆瓣联想返回非数组响应")
		}
		raw = trimmed
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, doubanSuggestTTL)
		}
	}

	var parsed []doubanWebSuggestItem
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	out := make([]SuggestItem, 0, len(parsed))
	for _, it := range parsed {
		// 过滤影人卡片，只保留影视条目
		if it.Type == "celebrity" {
			continue
		}
		id := strings.TrimSpace(it.ID)
		title := strings.TrimSpace(it.Title)
		if id == "" || title == "" {
			continue
		}
		subTitle := strings.TrimSpace(it.SubTitle)
		aliases := cleanSearchAliases(title, subTitle)

		mediaType := "movie"
		if it.Type == "tv" || strings.TrimSpace(it.Episode) != "" {
			mediaType = "tv"
		}

		subParts := make([]string, 0, 2)
		if subTitle != "" && !strings.EqualFold(subTitle, title) {
			subParts = append(subParts, subTitle)
		}
		if strings.TrimSpace(it.Year) != "" {
			subParts = append(subParts, strings.TrimSpace(it.Year))
		}

		out = append(out, SuggestItem{
			Title:     title,
			Subtitle:  strings.Join(subParts, " · "),
			Year:      strings.TrimSpace(it.Year),
			MediaID:   id,
			Source:    "douban",
			MediaType: mediaType,
			PosterURL: cleanPosterURL(it.Img),
			Aliases:   aliases,
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Service) suggestDoubanWeixin(ctx context.Context, q string, limit int) ([]SuggestItem, error) {
	cacheKey := "media:suggest:dbwx:" + strings.ToLower(q)
	var raw []byte
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			raw = cached
		}
	}
	if len(raw) == 0 {
		u := strings.TrimRight(s.doubanMobileBase, "/") + "/rexxar/api/v2/search/weixin?q=" + url.QueryEscape(q) + "&start=0&count=10"
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
		})
		if err != nil {
			return nil, err
		}
		if checkUpstreamErrorObject(fetched, "items") != nil {
			return nil, errors.New("豆瓣移动端搜索响应异常")
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, doubanSuggestTTL)
		}
	}

	var parsed doubanWeixinSearchResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	out := make([]SuggestItem, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		if item.TargetType != "movie" && item.TargetType != "tv" {
			continue
		}
		id := strings.TrimSpace(item.Target.ID)
		title := strings.TrimSpace(item.Target.Title)
		if id == "" || title == "" {
			continue
		}
		out = append(out, SuggestItem{
			Title:     title,
			Subtitle:  strings.TrimSpace(item.Target.CardSubtitle),
			Year:      strings.TrimSpace(item.Target.Year),
			MediaID:   id,
			Source:    "douban",
			MediaType: item.TargetType,
			PosterURL: cleanPosterURL(item.Target.CoverURL),
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// resolvePinyinToChinese 针对猫眼未收录的剧集/老片纯拼音（如 wurenshenghuan -> 无人生还），通过国内直连公开搜索建议还原为汉字片名。
func (s *Service) resolvePinyinToChinese(ctx context.Context, pinyin string) string {
	if s.pinyinSuggestBase == "" || !isLikelyPinyin(pinyin) {
		return ""
	}
	cacheKey := "media:pinyin:" + strings.ToLower(pinyin)
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			if kw := strings.TrimSpace(string(cached)); kw != "" {
				return kw
			}
		}
	}

	pctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	u := strings.TrimRight(s.pinyinSuggestBase, "/") + "/main/suggest?term=" + url.QueryEscape(pinyin) + "&main_ver=v1"
	raw, err := s.doGET(pctx, s.directDoer, u, map[string]string{
		"User-Agent": mobileUserAgent,
		"Accept":     "application/json",
	})
	if err != nil {
		return ""
	}

	var resp struct {
		Code   int `json:"code"`
		Result struct {
			Tag []struct {
				Value string `json:"value"`
				Name  string `json:"name"`
			} `json:"tag"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &resp) != nil || resp.Code != 0 {
		return ""
	}
	for _, tg := range resp.Result.Tag {
		cand := strings.TrimSpace(firstNonEmpty(tg.Value, tg.Name))
		if containsHan(cand) && len([]rune(cand)) <= 20 {
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, []byte(cand), 24*time.Hour)
			}
			return cand
		}
	}
	return ""
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func parseDoubanCardSubtitle(subtitle, explicitYear string) (year string, regions []string, genres []string) {
	year = strings.TrimSpace(explicitYear)
	parts := strings.Split(subtitle, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) == 0 {
		return year, nil, nil
	}
	idx := 0
	if y := extractYear(parts[0]); y != "" {
		if year == "" {
			year = y
		}
		idx = 1
	}
	if idx < len(parts) && parts[idx] != "" {
		regions = uniqueStrings(strings.Fields(parts[idx]))
		idx++
	}
	if idx < len(parts) && parts[idx] != "" {
		genres = uniqueStrings(strings.Fields(parts[idx]))
	}
	return year, regions, genres
}

func resolveDoubanMediaType(hint string, isShow, isTV bool, subtype, rawType string, genres []string) string {
	if isShow || subtype == "show" || hint == "variety" {
		return "variety"
	}
	for _, g := range genres {
		if g == "真人秀" || g == "脱口秀" {
			if isTV || hint == "variety" {
				return "variety"
			}
		}
	}
	if hint == "anime" {
		return "anime"
	}
	if isTV || subtype == "tv" || rawType == "tv" || hint == "tv" {
		for _, g := range genres {
			if g == "动画" {
				return "anime"
			}
		}
		return "tv"
	}
	return "movie"
}

func parseFlexibleInt(raw json.RawMessage) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	var n int
	if json.Unmarshal(trimmed, &n) == nil && n > 0 {
		return n
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		if n2, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n2 > 0 {
			return n2
		}
	}
	return 0
}

func hasActiveFilter(val string) bool {
	v := strings.TrimSpace(val)
	return v != "" && v != "全部" && v != "综合" && v != "不限" && v != "all"
}

func normalizeSort(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "T", "R", "S", "U":
		return strings.ToUpper(strings.TrimSpace(s))
	default:
		return ""
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
