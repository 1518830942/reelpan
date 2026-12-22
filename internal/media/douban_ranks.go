package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var doubanChartGenreTypeIDs = map[string]string{
	"科幻":  "17",
	"悬疑":  "10",
	"喜剧":  "24",
	"动作":  "5",
	"犯罪":  "3",
	"剧情":  "11",
	"爱情":  "13",
	"动画":  "25",
	"惊悚":  "19",
	"恐怖":  "20",
	"奇幻":  "16",
	"冒险":  "15",
	"战争":  "22",
	"历史":  "4",
	"传记":  "2",
	"灾难":  "12",
	"武侠":  "29",
	"纪录片": "1",
}

type doubanChartTopItem struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	CoverURL    string   `json:"cover_url"`
	Actors      []string `json:"actors"`
	ReleaseDate string   `json:"release_date"`
	Regions     []string `json:"regions"`
	Types       []string `json:"types"`
	Score       string   `json:"score"`
	VoteCount   int      `json:"vote_count"`
	Rank        int      `json:"rank"`
}

type doubanYearRanksResp struct {
	Groups []struct {
		Title               string `json:"title"`
		SelectedCollections []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"selected_collections"`
	} `json:"groups"`
}

func (s *Service) currentTime() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

// weightedRankScore 综合豆瓣评分与评价人数对数权重计算权威排行得分（兼顾高口碑与大众认可度，防止极少人数词条虚高霸榜）。
func weightedRankScore(rating float64, voteCount int) float64 {
	if rating <= 0 {
		return 0
	}
	votes := float64(voteCount)
	if votes < 20 {
		votes = 20
	}
	score := rating * (1.0 + 0.32*math.Log10(votes))
	if voteCount > 0 && voteCount < 120 {
		score *= 0.90
	}
	return score
}

// discoverMovieGenreRank 拉取豆瓣官方分类 Top 排行榜 (/j/chart/top_list)，上游异常时平滑回退高分推荐流。
func (s *Service) discoverMovieGenreRank(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	typeID, ok := doubanChartGenreTypeIDs[tag]
	if !ok {
		typeID = doubanChartGenreTypeIDs["科幻"]
		tag = "科幻"
	}

	fetcher := func(start, count int) ([]doubanStreamSlot, int, error) {
		cacheKey := fmt.Sprintf("media:db:chart_top:%s:%d:%d", typeID, start, count)
		var raw []byte
		if !p.Refresh && s.st != nil {
			if cached, ok := s.st.GetCache(cacheKey); ok {
				raw = cached
			}
		}
		if len(raw) == 0 {
			u := fmt.Sprintf("%s/j/chart/top_list?type=%s&interval_id=100%%3A90&action=&start=%d&limit=%d",
				strings.TrimRight(s.doubanWebBase, "/"), url.QueryEscape(typeID), start, count)
			fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
				return s.doGET(ctx, s.directDoer, u, doubanWebHeaders())
			})
			if err != nil {
				return nil, 0, err
			}
			trimmed := strings.TrimSpace(string(fetched))
			if trimmed == "" || trimmed[0] != '[' {
				return nil, 0, errors.New("豆瓣分类排行榜返回格式异常")
			}
			raw = fetched
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
			}
		}

		var parsed []doubanChartTopItem
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, 0, fmt.Errorf("解析豆瓣分类排行榜失败: %w", err)
		}

		slots := make([]doubanStreamSlot, 0, len(parsed))
		for idx, it := range parsed {
			id := strings.TrimSpace(it.ID)
			title := strings.TrimSpace(it.Title)
			if id == "" || title == "" {
				slots = append(slots, doubanStreamSlot{valid: false})
				continue
			}
			scoreVal, _ := strconv.ParseFloat(strings.TrimSpace(it.Score), 64)
			year := extractYear(it.ReleaseDate)
			hdCover := strings.Replace(it.CoverURL, "/s_ratio_poster/", "/m_ratio_poster/", 1)
			poster := cleanPosterURL(hdCover)

			var subParts []string
			if year != "" {
				subParts = append(subParts, year)
			}
			if len(it.Regions) > 0 {
				subParts = append(subParts, strings.Join(it.Regions, " "))
			}
			if len(it.Types) > 0 {
				subParts = append(subParts, strings.Join(it.Types, " "))
			}
			if len(it.Actors) > 0 {
				maxAct := 3
				if len(it.Actors) < maxAct {
					maxAct = len(it.Actors)
				}
				subParts = append(subParts, strings.Join(it.Actors[:maxAct], " "))
			}

			rk := it.Rank
			if rk <= 0 {
				rk = start + idx + 1
			}

			slots = append(slots, doubanStreamSlot{
				valid: true,
				card: MediaCard{
					ID:          id,
					Source:      "douban",
					MediaType:   "movie",
					Title:       title,
					Year:        year,
					Rating:      scoreVal,
					RatingCount: it.VoteCount,
					PosterURL:   poster,
					Subtitle:    strings.Join(subParts, " / "),
					Genres:      uniqueStrings(it.Types),
					Regions:     uniqueStrings(it.Regions),
					Badge:       fmt.Sprintf("TOP %d", rk),
				},
			})
		}
		return slots, 0, nil
	}

	page, err := paginateDoubanStream(p, tag, fetcher)
	if err == nil {
		return page, nil
	}

	// 回退保护：若网页版 /j/chart/top_list 偶发不可达，回退移动端高分分类推荐并生成排名徽标
	fbCacheKey := "media:db:mgenre_fb:v1:" + tag
	return s.serveCachedRankedPool(ctx, p, tag, fbCacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
		pool, fbErr := s.fetchRecommendGenreOrYearPool(ctx, "movie", tag, "", "7,10", p.Refresh)
		if fbErr != nil {
			return nil, err
		}
		return rankAndBadgeCards(pool), nil
	})
}

// discoverTVGenreRank 拉取豆瓣高分与高口碑剧集分类排行榜（按综合口碑热度权重生成 TOP 1..N）。
func (s *Service) discoverTVGenreRank(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	if strings.TrimSpace(tag) == "" {
		tag = "悬疑"
	}
	cacheKey := "media:db:tvgenre:v1:" + tag
	return s.serveCachedRankedPool(ctx, p, tag, cacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
		pool, err := s.fetchRecommendGenreOrYearPool(ctx, "tv", tag, "", "7,10", p.Refresh)
		if err != nil {
			return nil, err
		}
		return rankAndBadgeCards(pool), nil
	})
}

// discoverMoviePeriodRank 提供电影「周榜 / 月榜 / 半年榜 / 年榜 / 历年官方年度榜」真实周期排行榜。
func (s *Service) discoverMoviePeriodRank(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	now := s.currentTime()
	switch {
	case tag == "周榜":
		cacheKey := "media:db:mperiod:v1:week"
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 30*time.Minute, func() ([]MediaCard, error) {
			return s.buildMovieWeeklyPool(ctx, p.Refresh)
		})

	case tag == "月榜":
		cacheKey := "media:db:mperiod:v1:month:" + now.Format("2006-01-02")
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 30*time.Minute, func() ([]MediaCard, error) {
			return s.buildMovieWindowPool(ctx, now, 35, p.Refresh)
		})

	case tag == "半年榜":
		cacheKey := "media:db:mperiod:v1:half:" + now.Format("2006-01")
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
			return s.buildMovieWindowPool(ctx, now, 185, p.Refresh)
		})

	case tag == "年榜":
		yr := strconv.Itoa(now.Year())
		cacheKey := "media:db:mperiod:v1:year:" + yr
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
			return s.buildAnnualPool(ctx, "movie", yr, true, p.Refresh)
		})

	default:
		yr := extractYear(tag)
		if yr == "" {
			yr = strconv.Itoa(now.Year() - 1)
		}
		cacheKey := "media:db:mperiod:v1:annual:" + yr
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 6*time.Hour, func() ([]MediaCard, error) {
			return s.buildAnnualPool(ctx, "movie", yr, false, p.Refresh)
		})
	}
}

// discoverTVPeriodRank 提供剧集「周榜 / 月榜 / 半年榜 / 年榜 / 历年官方年度榜」真实周期排行榜。
func (s *Service) discoverTVPeriodRank(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	now := s.currentTime()
	switch {
	case tag == "周榜":
		cacheKey := "media:db:tvperiod:v1:week"
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 30*time.Minute, func() ([]MediaCard, error) {
			return s.buildTVWeeklyPool(ctx, p.Refresh)
		})

	case tag == "月榜":
		cacheKey := "media:db:tvperiod:v1:month:" + now.Format("2006-01-02")
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 30*time.Minute, func() ([]MediaCard, error) {
			return s.buildTVRecentWindowPool(ctx, now, false, p.Refresh)
		})

	case tag == "半年榜":
		cacheKey := "media:db:tvperiod:v1:half:" + now.Format("2006-01")
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
			return s.buildTVRecentWindowPool(ctx, now, true, p.Refresh)
		})

	case tag == "年榜":
		yr := strconv.Itoa(now.Year())
		cacheKey := "media:db:tvperiod:v1:year:" + yr
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, doubanDiscoverTTL, func() ([]MediaCard, error) {
			return s.buildAnnualPool(ctx, "tv", yr, true, p.Refresh)
		})

	default:
		yr := extractYear(tag)
		if yr == "" {
			yr = strconv.Itoa(now.Year() - 1)
		}
		cacheKey := "media:db:tvperiod:v1:annual:" + yr
		return s.serveCachedRankedPool(ctx, p, tag, cacheKey, 6*time.Hour, func() ([]MediaCard, error) {
			return s.buildAnnualPool(ctx, "tv", yr, false, p.Refresh)
		})
	}
}

func (s *Service) serveCachedRankedPool(
	ctx context.Context,
	p DiscoverParams,
	tag string,
	cacheKey string,
	ttl time.Duration,
	builder func() ([]MediaCard, error),
) (DiscoverPage, error) {
	var pool []MediaCard
	if !p.Refresh && s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			_ = json.Unmarshal(cached, &pool)
		}
	}

	if len(pool) == 0 {
		raw, err := s.fetchRawWithFlight(ctx, "rankpool:"+cacheKey, func() ([]byte, error) {
			built, bErr := builder()
			if bErr != nil {
				return nil, bErr
			}
			return json.Marshal(built)
		})
		if err != nil {
			return DiscoverPage{}, err
		}
		if err := json.Unmarshal(raw, &pool); err != nil {
			return DiscoverPage{}, err
		}
		if len(pool) > 0 && s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, ttl)
		}
	}

	filtered := pool
	if p.HideUnrated {
		filtered = make([]MediaCard, 0, len(pool))
		for _, c := range pool {
			if c.Rating > 0 {
				filtered = append(filtered, c)
			}
		}
	}

	total := len(filtered)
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

	if start >= total {
		return DiscoverPage{
			Main:      p.Main,
			Tag:       tag,
			Items:     []MediaCard{},
			Start:     start,
			NextStart: total,
			HasMore:   false,
			Total:     total,
		}, nil
	}

	end := start + limit
	if end > total {
		end = total
	}
	slice := make([]MediaCard, end-start)
	copy(slice, filtered[start:end])

	return DiscoverPage{
		Main:      p.Main,
		Tag:       tag,
		Items:     slice,
		Start:     start,
		NextStart: end,
		HasMore:   end < total,
		Total:     total,
	}, nil
}

// buildMovieWeeklyPool 融合豆瓣官方「一周口碑电影榜」与「实时热门电影 / 院线高分热映」，保留官方周榜前排顺位并扩展容量。
func (s *Service) buildMovieWeeklyPool(ctx context.Context, refresh bool) ([]MediaCard, error) {
	cols := []string{"movie_weekly_best", "movie_real_time_hotest", "movie_showing"}
	results := make([][]MediaCard, len(cols))
	errs := make([]error, len(cols))

	var wg sync.WaitGroup
	for i, colID := range cols {
		i, colID := i, colID
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots, _, err := s.makeCollectionFetcher(ctx, colID, "movie", false, refresh)(0, 25)
			if err != nil {
				errs[i] = err
				return
			}
			cards := make([]MediaCard, 0, len(slots))
			for _, sl := range slots {
				if sl.valid {
					cards = append(cards, sl.card)
				}
			}
			results[i] = cards
		}()
	}
	wg.Wait()

	if len(results[0]) == 0 && len(results[1]) == 0 && len(results[2]) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		return []MediaCard{}, nil
	}

	seen := make(map[string]struct{}, 48)
	out := make([]MediaCard, 0, 36)

	// 1. 豆瓣官方「一周口碑电影榜」严格按官方排名置顶
	for _, c := range results[0] {
		if _, ok := seen[c.ID]; ok {
			continue
		}
		seen[c.ID] = struct{}{}
		out = append(out, c)
	}

	// 2. 其余实时热门与热映高分新片按口碑热度得分补位
	var extra []MediaCard
	for _, list := range results[1:] {
		for _, c := range list {
			if _, ok := seen[c.ID]; ok || c.Rating <= 0 {
				continue
			}
			seen[c.ID] = struct{}{}
			extra = append(extra, c)
		}
	}
	sortCardsByWeightedScore(extra)
	out = append(out, extra...)
	stampRankBadges(out)
	return out, nil
}

// buildTVWeeklyPool 融合豆瓣官方「华语口碑剧集周榜」「全球口碑剧集周榜」与近期高分热播剧。
func (s *Service) buildTVWeeklyPool(ctx context.Context, refresh bool) ([]MediaCard, error) {
	cols := []string{"tv_chinese_best_weekly", "tv_global_best_weekly", "tv_real_time_hotest", "tv_hot"}
	results := make([][]MediaCard, len(cols))
	errs := make([]error, len(cols))

	var wg sync.WaitGroup
	for i, colID := range cols {
		i, colID := i, colID
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots, _, err := s.makeCollectionFetcher(ctx, colID, "tv", false, refresh)(0, 25)
			if err != nil {
				errs[i] = err
				return
			}
			cards := make([]MediaCard, 0, len(slots))
			for _, sl := range slots {
				if sl.valid {
					cards = append(cards, sl.card)
				}
			}
			results[i] = cards
		}()
	}
	wg.Wait()

	if len(results[0]) == 0 && len(results[1]) == 0 && len(results[2]) == 0 && len(results[3]) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		return []MediaCard{}, nil
	}

	seen := make(map[string]struct{}, 48)
	var weeklyOfficial, extra []MediaCard

	for _, list := range results[:2] {
		for _, c := range list {
			if _, ok := seen[c.ID]; ok {
				continue
			}
			seen[c.ID] = struct{}{}
			weeklyOfficial = append(weeklyOfficial, c)
		}
	}
	sortCardsByWeightedScore(weeklyOfficial)

	for _, list := range results[2:] {
		for _, c := range list {
			if _, ok := seen[c.ID]; ok || c.Rating <= 0 {
				continue
			}
			seen[c.ID] = struct{}{}
			extra = append(extra, c)
		}
	}
	sortCardsByWeightedScore(extra)

	out := make([]MediaCard, 0, len(weeklyOfficial)+len(extra))
	out = append(out, weeklyOfficial...)
	out = append(out, extra...)
	stampRankBadges(out)
	return out, nil
}

// buildMovieWindowPool 基于豆瓣真实上映日期 (year + release_date) 聚合近 30 天（月榜）或近 180 天（半年榜）口碑热度榜。
func (s *Service) buildMovieWindowPool(ctx context.Context, now time.Time, maxDays int, refresh bool) ([]MediaCard, error) {
	type reqSpec struct {
		col   string
		start int
		count int
	}
	specs := []reqSpec{
		{"movie_showing", 0, 50},
		{"movie_hot_gaia", 0, 50},
		{"movie_latest", 0, 50},
	}
	if maxDays > 60 {
		specs = append(specs,
			reqSpec{"movie_hot_gaia", 50, 50},
			reqSpec{"movie_latest", 50, 50},
		)
	}

	type rawTimedCard struct {
		card    MediaCard
		relDate time.Time
		hasDate bool
		fromCol string
	}

	batches := make([][]rawTimedCard, len(specs))
	errs := make([]error, len(specs))

	var wg sync.WaitGroup
	for i, sp := range specs {
		i, sp := i, sp
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := s.fetchCollectionRawItems(ctx, sp.col, sp.start, sp.count, refresh)
			if err != nil {
				errs[i] = err
				return
			}
			list := make([]rawTimedCard, 0, len(items))
			for _, it := range items {
				id := strings.TrimSpace(it.ID)
				title := strings.TrimSpace(it.Title)
				if id == "" || title == "" {
					continue
				}
				poster := cleanPosterURL(firstNonEmpty(it.Pic.Large, it.Cover.URL, it.CoverURL, it.Pic.Normal))
				subtitle := strings.TrimSpace(firstNonEmpty(it.CardSubtitle, it.Info))
				year, regions, genres := parseDoubanCardSubtitle(subtitle, it.Year)
				dt, hasDt := parseDoubanReleaseDate(year, it.ReleaseDate)
				if hasDt {
					dateLabel := dt.Format("2006-01-02")
					if strings.HasPrefix(subtitle, year+" / ") {
						subtitle = dateLabel + " / " + strings.TrimPrefix(subtitle, year+" / ")
					} else if subtitle != "" && !strings.Contains(subtitle, dateLabel) {
						subtitle = dateLabel + " / " + subtitle
					}
				}
				list = append(list, rawTimedCard{
					card: MediaCard{
						ID:            id,
						Source:        "douban",
						MediaType:     "movie",
						Title:         title,
						OriginalTitle: strings.TrimSpace(it.OriginalTitle),
						Year:          year,
						Rating:        it.Rating.Value,
						RatingCount:   it.Rating.Count,
						PosterURL:     poster,
						Subtitle:      subtitle,
						Genres:        genres,
						Regions:       regions,
					},
					relDate: dt,
					hasDate: hasDt,
					fromCol: sp.col,
				})
			}
			batches[i] = list
		}()
	}
	wg.Wait()

	byID := make(map[string]rawTimedCard, 160)
	for _, b := range batches {
		for _, item := range b {
			existing, exists := byID[item.card.ID]
			if !exists || (!existing.hasDate && item.hasDate) || (item.card.RatingCount > existing.card.RatingCount) {
				byID[item.card.ID] = item
			}
		}
	}
	if len(byID) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		return []MediaCard{}, nil
	}

	minVotes := 50
	if maxDays > 60 {
		minVotes = 100
	}

	collectWithin := func(windowDays int, requireVotes int) []MediaCard {
		out := make([]MediaCard, 0, 64)
		for _, item := range byID {
			if item.card.Rating <= 0 || item.card.RatingCount < requireVotes || !item.hasDate {
				continue
			}
			days := int(now.Sub(item.relDate).Hours() / 24)
			if days >= -7 && days <= windowDays {
				out = append(out, item.card)
			}
		}
		return out
	}

	selected := collectWithin(maxDays, minVotes)
	if len(selected) < 12 {
		selected = collectWithin(maxDays+30, 0)
	}
	// 兜底：若上游条目未携带具体月日字段（如离线测试桩或年初空窗），补充当期热映/热门已开分影片
	if len(selected) < 12 {
		seen := make(map[string]struct{}, len(selected)+24)
		for _, c := range selected {
			seen[c.ID] = struct{}{}
		}
		curYear := strconv.Itoa(now.Year())
		prevYear := strconv.Itoa(now.Year() - 1)
		for _, item := range byID {
			if _, ok := seen[item.card.ID]; ok || item.card.Rating <= 0 {
				continue
			}
			if item.card.Year == "" || item.card.Year == curYear || item.card.Year == prevYear || item.fromCol == "movie_showing" {
				seen[item.card.ID] = struct{}{}
				selected = append(selected, item.card)
			}
		}
	}

	return rankAndBadgeCards(selected), nil
}

func (s *Service) fetchCollectionRawItems(ctx context.Context, collectionID string, start, count int, refresh bool) ([]doubanCollectionItem, error) {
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
			return nil, err
		}
		if err := checkUpstreamErrorObject(fetched, "subject_collection_items"); err != nil {
			return nil, err
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
		}
	}
	var parsed doubanCollectionResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Items, nil
}

func parseDoubanReleaseDate(yearStr, relStr string) (time.Time, bool) {
	rel := strings.TrimSpace(relStr)
	if rel == "" {
		return time.Time{}, false
	}
	norm := strings.NewReplacer("/", "-", ".", "-", "年", "-", "月", "-", "日", "").Replace(rel)
	parts := strings.Split(strings.Trim(norm, "- "), "-")
	if len(parts) == 3 {
		y, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		d, err3 := strconv.Atoi(parts[2])
		if err1 == nil && err2 == nil && err3 == nil && y >= 1900 && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
			return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.Local), true
		}
	}
	if len(parts) == 2 {
		y, err1 := strconv.Atoi(strings.TrimSpace(yearStr))
		m, err2 := strconv.Atoi(parts[0])
		d, err3 := strconv.Atoi(parts[1])
		if err1 == nil && err2 == nil && err3 == nil && y >= 1900 && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
			return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.Local), true
		}
	}
	return time.Time{}, false
}

// buildTVRecentWindowPool 基于豆瓣按最新首播时间逆序流 (sort=R) 与热播剧集池构建剧集「月榜」与「半年榜」。
func (s *Service) buildTVRecentWindowPool(ctx context.Context, now time.Time, isHalfYear bool, refresh bool) ([]MediaCard, error) {
	curYear := strconv.Itoa(now.Year())
	prevYear := strconv.Itoa(now.Year() - 1)

	type recTask struct {
		year  string
		start int
		count int
	}
	var tasks []recTask
	if !isHalfYear {
		tasks = append(tasks, recTask{curYear, 0, 40})
		if now.Month() == time.January {
			tasks = append(tasks, recTask{prevYear, 0, 25})
		}
	} else {
		tasks = append(tasks, recTask{curYear, 0, 50}, recTask{curYear, 50, 50})
		if now.Month() <= time.June {
			tasks = append(tasks, recTask{prevYear, 0, 50})
		}
	}

	results := make([][]MediaCard, len(tasks)+1)
	errs := make([]error, len(tasks)+1)

	var wg sync.WaitGroup
	for i, tk := range tasks {
		i, tk := i, tk
		wg.Add(1)
		go func() {
			defer wg.Done()
			cards, err := s.fetchRecommendBatch(ctx, "tv", "", tk.year, "R", "5,10", tk.start, tk.count, refresh)
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = cards
		}()
	}

	if !isHalfYear && len(tasks) == 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots, _, err := s.makeCollectionFetcher(ctx, "tv_hot", "tv", false, refresh)(0, 30)
			if err != nil {
				errs[len(tasks)] = err
				return
			}
			cards := make([]MediaCard, 0, len(slots))
			for _, sl := range slots {
				if sl.valid && sl.card.Rating > 0 && (sl.card.Year == "" || sl.card.Year == curYear) {
					cards = append(cards, sl.card)
				}
			}
			results[len(tasks)] = cards
		}()
	}
	wg.Wait()

	seen := make(map[string]struct{}, 120)
	pool := make([]MediaCard, 0, 96)
	for _, batch := range results {
		for _, c := range batch {
			if _, ok := seen[c.ID]; ok || c.Rating <= 0 {
				continue
			}
			// 过滤混入电视剧推荐流的纯真人秀综艺条目（综艺由独立栏目承载）
			if strings.Contains(c.Subtitle, "真人秀") {
				continue
			}
			seen[c.ID] = struct{}{}
			pool = append(pool, c)
		}
	}
	// 若最新首播流在冷门时段结果偏少，自动由近期热门剧集补足
	if !isHalfYear && len(pool) < 10 {
		if slots, _, err := s.makeCollectionFetcher(ctx, "tv_hot", "tv", false, refresh)(0, 25); err == nil {
			for _, sl := range slots {
				if !sl.valid || sl.card.Rating <= 0 || strings.Contains(sl.card.Subtitle, "真人秀") {
					continue
				}
				if _, ok := seen[sl.card.ID]; !ok {
					seen[sl.card.ID] = struct{}{}
					pool = append(pool, sl.card)
				}
			}
		}
	}
	if len(pool) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		return []MediaCard{}, nil
	}
	return rankAndBadgeCards(pool), nil
}

// buildAnnualPool 聚合豆瓣官方年度榜单 (/rexxar/api/v2/{movie|tv}/year_ranks) 与全年高分高热度池。
func (s *Service) buildAnnualPool(ctx context.Context, kind, yearStr string, includeRecommend bool, refresh bool) ([]MediaCard, error) {
	var (
		wg            sync.WaitGroup
		officialCards []MediaCard
		recCards      []MediaCard
		offErr        error
		recErr        error
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		officialCards, offErr = s.fetchOfficialYearRanks(ctx, kind, yearStr, refresh)
	}()

	if includeRecommend {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recCards, recErr = s.fetchRecommendGenreOrYearPool(ctx, kind, "", yearStr, "6,10", refresh)
		}()
	}
	wg.Wait()

	if len(officialCards) == 0 && len(recCards) == 0 && !includeRecommend {
		// 若官方年度榜单尚未发布或网络受阻，自动用该年份高分热度池兜底
		recCards, recErr = s.fetchRecommendGenreOrYearPool(ctx, kind, "", yearStr, "7,10", refresh)
	}

	if len(officialCards) == 0 && len(recCards) == 0 {
		if offErr != nil {
			return nil, offErr
		}
		if recErr != nil {
			return nil, recErr
		}
		return []MediaCard{}, nil
	}

	seen := make(map[string]struct{}, len(officialCards)+len(recCards))
	merged := make([]MediaCard, 0, len(officialCards)+len(recCards))
	for _, list := range [][]MediaCard{officialCards, recCards} {
		for _, c := range list {
			if _, ok := seen[c.ID]; ok || c.Rating <= 0 {
				continue
			}
			seen[c.ID] = struct{}{}
			merged = append(merged, c)
		}
	}
	return rankAndBadgeCards(merged), nil
}

func (s *Service) fetchOfficialYearRanks(ctx context.Context, kind, yearStr string, refresh bool) ([]MediaCard, error) {
	cacheKey := fmt.Sprintf("media:db:year_ranks:%s:%s", kind, yearStr)
	var raw []byte
	if !refresh && s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			raw = cached
		}
	}
	if len(raw) == 0 {
		u := fmt.Sprintf("%s/rexxar/api/v2/%s/year_ranks?year=%s",
			strings.TrimRight(s.doubanMobileBase, "/"), url.PathEscape(kind), url.QueryEscape(yearStr))
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
		})
		if err != nil {
			return nil, err
		}
		if err := checkUpstreamErrorObject(fetched, "groups"); err != nil {
			return nil, err
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, 12*time.Hour)
		}
	}

	var parsed doubanYearRanksResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	var colIDs []string
	seenCol := map[string]bool{}
	for _, g := range parsed.Groups {
		for _, col := range g.SelectedCollections {
			cid := strings.TrimSpace(col.ID)
			cname := strings.TrimSpace(firstNonEmpty(col.Name, col.Title))
			if cid == "" || seenCol[cid] {
				continue
			}
			// 跳过纯影人/角色类非作品榜单
			if strings.Contains(cname, "影人") || strings.Contains(cname, "演员") || strings.Contains(cname, "角色") {
				continue
			}
			seenCol[cid] = true
			colIDs = append(colIDs, cid)
			if len(colIDs) >= 8 {
				break
			}
		}
		if len(colIDs) >= 8 {
			break
		}
	}
	if len(colIDs) == 0 {
		return nil, nil
	}

	defaultMT := "movie"
	if kind == "tv" {
		defaultMT = "tv"
	}

	batches := make([][]MediaCard, len(colIDs))
	var wg sync.WaitGroup
	for i, cid := range colIDs {
		i, cid := i, cid
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots, _, err := s.makeCollectionFetcher(ctx, cid, defaultMT, false, refresh)(0, 20)
			if err != nil {
				return
			}
			list := make([]MediaCard, 0, len(slots))
			for _, sl := range slots {
				if sl.valid && sl.card.Rating > 0 {
					list = append(list, sl.card)
				}
			}
			batches[i] = list
		}()
	}
	wg.Wait()

	seen := make(map[string]struct{}, 96)
	out := make([]MediaCard, 0, 80)
	for _, b := range batches {
		for _, c := range b {
			if _, ok := seen[c.ID]; ok {
				continue
			}
			seen[c.ID] = struct{}{}
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *Service) fetchRecommendGenreOrYearPool(ctx context.Context, kind, genre, yearStr, scoreRange string, refresh bool) ([]MediaCard, error) {
	sorts := []string{"T", "S"}
	batches := make([][]MediaCard, len(sorts))
	errs := make([]error, len(sorts))

	var wg sync.WaitGroup
	for i, sm := range sorts {
		i, sm := i, sm
		wg.Add(1)
		go func() {
			defer wg.Done()
			cards, err := s.fetchRecommendBatch(ctx, kind, genre, yearStr, sm, scoreRange, 0, 50, refresh)
			if err != nil {
				errs[i] = err
				return
			}
			batches[i] = cards
		}()
	}
	wg.Wait()

	seen := make(map[string]struct{}, 96)
	out := make([]MediaCard, 0, 80)
	for _, b := range batches {
		for _, c := range b {
			if _, ok := seen[c.ID]; ok || c.Rating <= 0 {
				continue
			}
			seen[c.ID] = struct{}{}
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
	}
	return out, nil
}

func (s *Service) fetchRecommendBatch(
	ctx context.Context,
	kind, genre, yearStr, sortMode, scoreRange string,
	start, count int,
	refresh bool,
) ([]MediaCard, error) {
	selectedCat := make(map[string]string, 2)
	var tagParts []string
	defaultMT := "movie"

	if kind == "tv" {
		defaultMT = "tv"
		selectedCat["类型"] = "电视剧"
		if genre == "动画" {
			defaultMT = "anime"
		}
		if hasActiveFilter(genre) {
			selectedCat["形式"] = strings.TrimSpace(genre)
			tagParts = append(tagParts, strings.TrimSpace(genre))
		}
	} else {
		if hasActiveFilter(genre) {
			selectedCat["类型"] = strings.TrimSpace(genre)
			tagParts = append(tagParts, strings.TrimSpace(genre))
		}
	}
	if hasActiveFilter(yearStr) {
		tagParts = append(tagParts, strings.TrimSpace(yearStr))
	}
	tagParts = uniqueStrings(tagParts)
	catJSON, _ := json.Marshal(selectedCat)
	tagsJoined := strings.Join(tagParts, ",")

	cacheKey := fmt.Sprintf("media:db:rankrec:%s:%s:%s:%s:%s:%d:%d",
		kind, string(catJSON), tagsJoined, sortMode, scoreRange, start, count)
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
		if tagsJoined != "" {
			q.Set("tags", tagsJoined)
		}
		if sortMode != "" {
			q.Set("sort", sortMode)
		}
		if scoreRange != "" {
			q.Set("score_range", scoreRange)
		}
		u := fmt.Sprintf("%s/rexxar/api/v2/%s/recommend?%s",
			strings.TrimRight(s.doubanMobileBase, "/"), url.PathEscape(kind), q.Encode())
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, doubanMobileHeaders())
		})
		if err != nil {
			return nil, err
		}
		if err := checkUpstreamErrorObject(fetched, "items"); err != nil {
			return nil, err
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, doubanDiscoverTTL)
		}
	}

	slots, _, err := parseDoubanRecommendSlots(raw, defaultMT)
	if err != nil {
		return nil, err
	}
	out := make([]MediaCard, 0, len(slots))
	for _, sl := range slots {
		if sl.valid {
			out = append(out, sl.card)
		}
	}
	return out, nil
}

func sortCardsByWeightedScore(cards []MediaCard) {
	sort.SliceStable(cards, func(i, j int) bool {
		si := weightedRankScore(cards[i].Rating, cards[i].RatingCount)
		sj := weightedRankScore(cards[j].Rating, cards[j].RatingCount)
		if math.Abs(si-sj) > 1e-6 {
			return si > sj
		}
		if cards[i].Rating != cards[j].Rating {
			return cards[i].Rating > cards[j].Rating
		}
		if cards[i].RatingCount != cards[j].RatingCount {
			return cards[i].RatingCount > cards[j].RatingCount
		}
		return cards[i].ID < cards[j].ID
	})
}

func stampRankBadges(cards []MediaCard) {
	for i := range cards {
		cards[i].Badge = fmt.Sprintf("TOP %d", i+1)
	}
}

func rankAndBadgeCards(cards []MediaCard) []MediaCard {
	out := make([]MediaCard, len(cards))
	copy(out, cards)
	sortCardsByWeightedScore(out)
	stampRankBadges(out)
	return out
}
