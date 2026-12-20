package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maoyanBoxOfficeTTL = 20 * time.Minute
	maoyanDetailTTL    = 24 * time.Hour
	maoyanSuggestTTL   = 30 * time.Minute
	mobileUserAgent    = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
)

type maoyanMovieOnItem struct {
	ID             int     `json:"id"`
	Nm             string  `json:"nm"`
	Img            string  `json:"img"`
	Sc             float64 `json:"sc"`
	Wish           int     `json:"wish"`
	Star           string  `json:"star"`
	Rt             string  `json:"rt"`
	ShowInfo       string  `json:"showInfo"`
	Version        string  `json:"version"`
	ComingTitle    string  `json:"comingTitle"`
	GlobalReleased bool    `json:"globalReleased"`
}

type maoyanOnInfoResp struct {
	MovieIDs  []int               `json:"movieIds"`
	MovieList []maoyanMovieOnItem `json:"movieList"`
}

type maoyanMoreComingResp struct {
	Coming    []maoyanMovieOnItem `json:"coming"`
	MovieList []maoyanMovieOnItem `json:"movieList"`
}

type maoyanDetailResp struct {
	DetailMovie struct {
		ID       int     `json:"id"`
		Nm       string  `json:"nm"`
		Enm      string  `json:"enm"`
		Img      string  `json:"img"`
		AlbumImg string  `json:"albumImg"`
		Cat      string  `json:"cat"`
		Src      string  `json:"src"`
		PubDesc  string  `json:"pubDesc"`
		Rt       string  `json:"rt"`
		Dur      int     `json:"dur"`
		Sc       float64 `json:"sc"`
		Snum     int     `json:"snum"`
		Wish     int     `json:"wish"`
		Dra      string  `json:"dra"`
		Dir      string  `json:"dir"`
		Star     string  `json:"star"`
		Ver      string  `json:"ver"`
	} `json:"detailMovie"`
}

type maoyanSearchResp struct {
	Movies struct {
		List []struct {
			ID         int     `json:"id"`
			Nm         string  `json:"nm"`
			Enm        string  `json:"enm"`
			MovieAlias string  `json:"movieAlias"`
			Img        string  `json:"img"`
			Cat        string  `json:"cat"`
			Dir        string  `json:"dir"`
			Act        string  `json:"act"`
			PubDesc    string  `json:"pubDesc"`
			Rt         string  `json:"rt"`
			Frt        string  `json:"frt"`
			Sc         float64 `json:"sc"`
			MovieType  int     `json:"movieType"`
		} `json:"list"`
	} `json:"movies"`
}

func maoyanHeaders() map[string]string {
	return map[string]string{
		"Referer":    "https://m.maoyan.com/",
		"User-Agent": mobileUserAgent,
		"Accept":     "application/json, text/plain, */*",
	}
}

func (s *Service) discoverMaoyanBoxOffice(ctx context.Context, p DiscoverParams, tag string) (DiscoverPage, error) {
	info, err := s.loadMaoyanOnInfo(ctx, p.Refresh)
	if err != nil {
		return DiscoverPage{}, err
	}

	byID := make(map[int]maoyanMovieOnItem, len(info.MovieList)+16)
	orderedIDs := make([]int, 0, len(info.MovieIDs)+len(info.MovieList))
	seenID := make(map[int]struct{}, len(info.MovieIDs)+len(info.MovieList))

	for _, it := range info.MovieList {
		if it.ID <= 0 {
			continue
		}
		byID[it.ID] = it
	}
	for _, id := range info.MovieIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seenID[id]; !ok {
			seenID[id] = struct{}{}
			orderedIDs = append(orderedIDs, id)
		}
	}
	for _, it := range info.MovieList {
		if it.ID <= 0 {
			continue
		}
		if _, ok := seenID[it.ID]; !ok {
			seenID[it.ID] = struct{}{}
			orderedIDs = append(orderedIDs, it.ID)
		}
	}

	total := len(orderedIDs)
	start := p.Start
	if start < 0 {
		start = 0
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if start >= total {
		return DiscoverPage{
			Main:      "maoyan_boxoffice",
			Tag:       tag,
			Items:     []MediaCard{},
			Start:     start,
			NextStart: total,
			HasMore:   false,
			Total:     total,
		}, nil
	}

	maxProbes := 1
	if p.HideUnrated {
		maxProbes = 4
	}

	items := make([]MediaCard, 0, limit)
	cursor := start

	for probe := 0; probe < maxProbes && cursor < total && len(items) < limit; probe++ {
		batchEnd := cursor + limit
		if batchEnd > total {
			batchEnd = total
		}
		batchIDs := orderedIDs[cursor:batchEnd]

		// 找出不在首屏列表中、或缺失海报/评分的 movieIds，批量调用 moreComingList 补全
		missing := make([]int, 0, len(batchIDs))
		for _, id := range batchIDs {
			cur, exists := byID[id]
			if !exists || strings.TrimSpace(cur.Img) == "" || cur.Sc <= 0 {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			s.hydrateMaoyanItems(ctx, missing, byID, p.Refresh)
		}

		for _, id := range batchIDs {
			rank := cursor + 1
			cursor++
			it, ok := byID[id]
			if !ok || strings.TrimSpace(it.Nm) == "" {
				continue
			}
			card := maoyanItemToCard(it, rank)
			if p.HideUnrated && card.Rating <= 0 {
				continue
			}
			items = append(items, card)
			if len(items) >= limit {
				break
			}
		}
	}

	return DiscoverPage{
		Main:      "maoyan_boxoffice",
		Tag:       tag,
		Items:     items,
		Start:     start,
		NextStart: cursor,
		HasMore:   cursor < total,
		Total:     total,
	}, nil
}

func (s *Service) loadMaoyanOnInfo(ctx context.Context, refresh bool) (*maoyanOnInfoResp, error) {
	cacheKey := "media:maoyan:oninfo:v1"
	if !refresh && s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var parsed maoyanOnInfoResp
			if err := json.Unmarshal(cached, &parsed); err == nil && (len(parsed.MovieList) > 0 || len(parsed.MovieIDs) > 0) {
				return &parsed, nil
			}
		}
	}

	targetURL := strings.TrimRight(s.maoyanBase, "/") + "/ajax/movieOnInfoList"
	raw, err := s.fetchRawWithFlight(ctx, "maoyan:oninfo", func() ([]byte, error) {
		return s.doGET(ctx, s.directDoer, targetURL, maoyanHeaders())
	})
	if err != nil {
		return nil, err
	}

	if err := checkUpstreamErrorObject(raw, "movieList", "movieIds"); err != nil {
		return nil, err
	}

	var parsed maoyanOnInfoResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析猫眼热映榜失败: %w", err)
	}
	if len(parsed.MovieList) == 0 && len(parsed.MovieIDs) == 0 {
		return nil, errors.New("猫眼热映榜返回空列表")
	}

	if s.st != nil {
		_ = s.st.SetCache(cacheKey, raw, maoyanBoxOfficeTTL)
	}
	return &parsed, nil
}

func (s *Service) hydrateMaoyanItems(ctx context.Context, ids []int, dst map[int]maoyanMovieOnItem, refresh bool) {
	const chunkSize = 12
	base := strings.TrimRight(s.maoyanBase, "/")

	for i := 0; i < len(ids); i += chunkSize {
		end := i + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[i:end]
		strIDs := make([]string, len(chunk))
		for j, id := range chunk {
			strIDs[j] = strconv.Itoa(id)
		}
		joined := strings.Join(strIDs, ",")
		cacheKey := "media:maoyan:more:" + joined

		var raw []byte
		if !refresh && s.st != nil {
			if cached, ok := s.st.GetCache(cacheKey); ok {
				raw = cached
			}
		}
		if len(raw) == 0 {
			u := base + "/ajax/moreComingList?token=&movieIds=" + url.QueryEscape(joined)
			fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
				return s.doGET(ctx, s.directDoer, u, maoyanHeaders())
			})
			if err != nil {
				continue
			}
			if checkUpstreamErrorObject(fetched, "coming", "movieList") != nil {
				continue
			}
			raw = fetched
			if s.st != nil {
				_ = s.st.SetCache(cacheKey, raw, maoyanBoxOfficeTTL)
			}
		}

		var more maoyanMoreComingResp
		if json.Unmarshal(raw, &more) != nil {
			continue
		}
		mergedList := append(more.Coming, more.MovieList...)
		for _, extra := range mergedList {
			if extra.ID <= 0 {
				continue
			}
			prev, exists := dst[extra.ID]
			if !exists {
				dst[extra.ID] = extra
				continue
			}
			if strings.TrimSpace(prev.Nm) == "" && extra.Nm != "" {
				prev.Nm = extra.Nm
			}
			if strings.TrimSpace(prev.Img) == "" && extra.Img != "" {
				prev.Img = extra.Img
			}
			if prev.Sc <= 0 && extra.Sc > 0 {
				prev.Sc = extra.Sc
			}
			if prev.Wish <= 0 && extra.Wish > 0 {
				prev.Wish = extra.Wish
			}
			if strings.TrimSpace(prev.Star) == "" && extra.Star != "" {
				prev.Star = extra.Star
			}
			if strings.TrimSpace(prev.Rt) == "" && extra.Rt != "" {
				prev.Rt = extra.Rt
			}
			if strings.TrimSpace(prev.ShowInfo) == "" && extra.ShowInfo != "" {
				prev.ShowInfo = extra.ShowInfo
			}
			dst[extra.ID] = prev
		}
	}
}

func maoyanItemToCard(it maoyanMovieOnItem, rank int) MediaCard {
	subParts := make([]string, 0, 3)
	if it.Rt != "" {
		subParts = append(subParts, it.Rt)
	}
	if it.Star != "" {
		subParts = append(subParts, strings.ReplaceAll(it.Star, ",", " "))
	}
	if it.ShowInfo != "" {
		subParts = append(subParts, it.ShowInfo)
	}

	badge := ""
	if rank > 0 && rank <= 10 {
		badge = fmt.Sprintf("热映 #%d", rank)
	} else if it.Sc <= 0 && it.Wish > 0 {
		if it.Wish >= 10000 {
			badge = fmt.Sprintf("%.1f万想看", float64(it.Wish)/10000.0)
		} else {
			badge = fmt.Sprintf("%d想看", it.Wish)
		}
	}

	return MediaCard{
		ID:        strconv.Itoa(it.ID),
		Source:    "maoyan",
		MediaType: "movie",
		Title:     strings.TrimSpace(it.Nm),
		Year:      extractYear(it.Rt, it.ComingTitle),
		Rating:    it.Sc,
		PosterURL: cleanPosterURL(it.Img),
		Subtitle:  strings.Join(subParts, " / "),
		Badge:     badge,
	}
}

func (s *Service) fetchMaoyanDetail(ctx context.Context, cleanID string) (*MediaDetail, error) {
	cacheKey := "media:detail:maoyan:" + cleanID
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			var det MediaDetail
			if err := json.Unmarshal(cached, &det); err == nil && det.ID != "" && det.Title != "" {
				ensureDetailSlices(&det)
				return &det, nil
			}
		}
	}

	targetURL := strings.TrimRight(s.maoyanBase, "/") + "/ajax/detailmovie?movieId=" + url.QueryEscape(cleanID)
	raw, err := s.fetchRawWithFlight(ctx, "maoyan:det:"+cleanID, func() ([]byte, error) {
		return s.doGET(ctx, s.directDoer, targetURL, maoyanHeaders())
	})
	if err != nil {
		return nil, err
	}

	if err := checkUpstreamErrorObject(raw, "detailMovie"); err != nil {
		return nil, err
	}

	var parsed maoyanDetailResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析猫眼影片详情失败: %w", err)
	}
	dm := parsed.DetailMovie
	title := strings.TrimSpace(dm.Nm)
	if dm.ID <= 0 || title == "" {
		return nil, errors.New("未找到对应的猫眼影片详情")
	}

	orig := strings.TrimSpace(dm.Enm)
	if orig == title {
		orig = ""
	}
	var aliases []string
	if orig != "" {
		aliases = cleanSearchAliases(title, orig)
	}

	poster := cleanPosterURL(dm.Img)
	if poster == "" {
		poster = cleanPosterURL(dm.AlbumImg)
	}

	genres := splitMultiSep(dm.Cat)
	regions := splitMultiSep(dm.Src)
	directors := splitMultiSep(dm.Dir)
	actors := splitMultiSep(dm.Star)
	year := extractYear(dm.PubDesc, dm.Rt)

	duration := ""
	if dm.Dur > 0 {
		duration = fmt.Sprintf("%d分钟", dm.Dur)
	}

	subParts := make([]string, 0, 4)
	if dm.PubDesc != "" {
		subParts = append(subParts, dm.PubDesc)
	} else if year != "" {
		subParts = append(subParts, year)
	}
	if len(regions) > 0 {
		subParts = append(subParts, strings.Join(regions, " "))
	}
	if len(genres) > 0 {
		subParts = append(subParts, strings.Join(genres, " "))
	}
	if duration != "" {
		subParts = append(subParts, duration)
	}

	det := &MediaDetail{
		MediaCard: MediaCard{
			ID:            cleanID,
			Source:        "maoyan",
			MediaType:     "movie",
			Title:         title,
			OriginalTitle: orig,
			Aliases:       aliases,
			Year:          year,
			Rating:        dm.Sc,
			RatingCount:   dm.Snum,
			PosterURL:     poster,
			Subtitle:      strings.Join(subParts, " / "),
			Genres:        genres,
			Regions:       regions,
		},
		Summary:     stripHTMLTags(dm.Dra),
		Directors:   directors,
		Actors:      actors,
		Duration:    duration,
		ExternalURL: "https://m.maoyan.com/movie/" + cleanID,
	}
	ensureDetailSlices(det)

	if s.st != nil {
		if payload, err := json.Marshal(det); err == nil {
			_ = s.st.SetCache(cacheKey, payload, maoyanDetailTTL)
		}
	}
	return det, nil
}

func (s *Service) suggestMaoyan(ctx context.Context, query string, limit int) ([]SuggestItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	cacheKey := "media:suggest:maoyan:" + strings.ToLower(q)
	var raw []byte
	if s.st != nil {
		if cached, ok := s.st.GetCache(cacheKey); ok {
			raw = cached
		}
	}
	if len(raw) == 0 {
		u := strings.TrimRight(s.maoyanBase, "/") + "/ajax/search?kw=" + url.QueryEscape(q) + "&cityId=1&stype=-1"
		fetched, err := s.fetchRawWithFlight(ctx, cacheKey, func() ([]byte, error) {
			return s.doGET(ctx, s.directDoer, u, maoyanHeaders())
		})
		if err != nil {
			return nil, err
		}
		if checkUpstreamErrorObject(fetched) != nil {
			return nil, errors.New("猫眼搜索响应异常")
		}
		raw = fetched
		if s.st != nil {
			_ = s.st.SetCache(cacheKey, raw, maoyanSuggestTTL)
		}
	}

	var parsed maoyanSearchResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	out := make([]SuggestItem, 0, len(parsed.Movies.List))
	for _, m := range parsed.Movies.List {
		title := strings.TrimSpace(m.Nm)
		if m.ID <= 0 || title == "" {
			continue
		}
		aliases := cleanSearchAliases(title, m.Enm, m.MovieAlias)
		year := extractYear(m.PubDesc, m.Rt, m.Frt)

		subParts := make([]string, 0, 3)
		if strings.TrimSpace(m.Enm) != "" && !strings.EqualFold(strings.TrimSpace(m.Enm), title) {
			subParts = append(subParts, strings.TrimSpace(m.Enm))
		}
		if year != "" {
			subParts = append(subParts, year)
		}
		if strings.TrimSpace(m.Cat) != "" {
			subParts = append(subParts, strings.ReplaceAll(m.Cat, ",", " "))
		}

		mediaType := "movie"
		if m.MovieType == 1 || m.MovieType == 2 {
			mediaType = "tv"
		}

		out = append(out, SuggestItem{
			Title:     title,
			Subtitle:  strings.Join(subParts, " · "),
			Year:      year,
			MediaID:   strconv.Itoa(m.ID),
			Source:    "maoyan",
			MediaType: mediaType,
			PosterURL: cleanPosterURL(m.Img),
			Aliases:   aliases,
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}
