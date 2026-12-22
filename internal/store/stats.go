package store

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

var knownGenreTokens = map[string]bool{
	"剧情": true, "喜剧": true, "动作": true, "爱情": true, "科幻": true, "动画": true,
	"悬疑": true, "惊悚": true, "恐怖": true, "犯罪": true, "奇幻": true, "冒险": true,
	"战争": true, "历史": true, "传记": true, "灾难": true, "武侠": true, "古装": true,
	"家庭": true, "纪录片": true, "音乐": true, "歌舞": true, "运动": true, "西部": true,
	"黑色电影": true, "短片": true, "儿童": true, "真人秀": true, "脱口秀": true, "同性": true,
}

var knownRegionTokens = map[string]bool{
	"中国大陆": true, "中国香港": true, "中国台湾": true, "美国": true, "日本": true, "韩国": true,
	"英国": true, "法国": true, "德国": true, "意大利": true, "西班牙": true, "加拿大": true,
	"澳大利亚": true, "印度": true, "泰国": true, "俄罗斯": true, "丹麦": true, "瑞典": true,
	"挪威": true, "比利时": true, "瑞士": true, "荷兰": true, "波兰": true, "爱尔兰": true,
	"新西兰": true, "巴西": true, "阿根廷": true, "墨西哥": true, "伊朗": true, "新加坡": true,
	"马来西亚": true, "奥地利": true, "捷克": true, "苏联": true, "西德": true, "香港": true, "台湾": true,
}

func (s *Store) GetWatchStats(year string) (WatchStats, error) {
	now := time.Now()
	curYear := strconv.Itoa(now.Year())
	curMonth := now.Format("2006-01")

	selYear := strings.TrimSpace(year)
	if selYear == "" || strings.EqualFold(selYear, "all") {
		selYear = "all"
	} else if len(selYear) != 4 {
		selYear = "all"
	} else if _, err := strconv.Atoi(selYear); err != nil {
		selYear = "all"
	}

	allItems, err := s.ListWatchlist("all")
	if err != nil {
		return WatchStats{}, err
	}

	var savedCount, wishCount int
	_ = s.readDB.QueryRow(`SELECT COUNT(*) FROM saved_resources`).Scan(&savedCount)
	_ = s.readDB.QueryRow(`SELECT COUNT(*) FROM wish_requests WHERE status = 'pending'`).Scan(&wishCount)

	stats := WatchStats{
		SelectedYear:   selYear,
		AvailableYears: []string{},
		SavedCount:     savedCount,
		WishCount:      wishCount,
		MonthlyCounts:  []MonthlyStat{},
		TopGenres:      []BucketStat{},
		TopRegions:     []BucketStat{},
		ReleaseDecades: []BucketStat{},
		Timeline:       []WatchlistItem{},
	}

	yearSet := map[string]bool{curYear: true}
	var allWatched []WatchlistItem

	for _, it := range allItems {
		switch it.Status {
		case "want":
			stats.WantCount++
		case "watching":
			stats.WatchingCount++
		case "watched":
			effDate := effectiveWatchedDate(it)
			it.WatchedAt = effDate
			allWatched = append(allWatched, it)
			stats.TotalWatched++
			if len(effDate) >= 4 {
				yr := effDate[:4]
				yearSet[yr] = true
				if yr == curYear {
					stats.ThisYearWatched++
				}
			}
			if len(effDate) >= 7 && effDate[:7] == curMonth {
				stats.ThisMonthWatched++
			}
		}
	}

	for yr := range yearSet {
		stats.AvailableYears = append(stats.AvailableYears, yr)
	}
	sort.Slice(stats.AvailableYears, func(i, j int) bool {
		return stats.AvailableYears[i] > stats.AvailableYears[j]
	})

	// 按观影日期降序、更新时间降序排列已看记录
	sort.SliceStable(allWatched, func(i, j int) bool {
		if allWatched[i].WatchedAt != allWatched[j].WatchedAt {
			return allWatched[i].WatchedAt > allWatched[j].WatchedAt
		}
		return allWatched[i].UpdatedAt > allWatched[j].UpdatedAt
	})

	// 构建月度统计桶
	monthIndex := make(map[string]int, 12)
	if selYear != "all" {
		for m := 1; m <= 12; m++ {
			mk := fmt.Sprintf("%s-%02d", selYear, m)
			monthIndex[mk] = len(stats.MonthlyCounts)
			stats.MonthlyCounts = append(stats.MonthlyCounts, MonthlyStat{
				Month: mk,
				Label: fmt.Sprintf("%d月", m),
				Count: 0,
			})
		}
	} else {
		// 近 12 个月滚动月度趋势
		baseMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
		for offset := -11; offset <= 0; offset++ {
			t := baseMonth.AddDate(0, offset, 0)
			mk := t.Format("2006-01")
			lbl := fmt.Sprintf("%d月", int(t.Month()))
			if t.Year() != now.Year() && t.Month() == time.January {
				lbl = fmt.Sprintf("%02d/1月", t.Year()%100)
			}
			monthIndex[mk] = len(stats.MonthlyCounts)
			stats.MonthlyCounts = append(stats.MonthlyCounts, MonthlyStat{
				Month: mk,
				Label: lbl,
				Count: 0,
			})
		}
	}

	var (
		doubanSum   float64
		doubanCnt   int
		personalSum float64
		personalCnt int
	)
	genreCounts := map[string]int{}
	regionCounts := map[string]int{}
	decadeCounts := map[string]int{}

	for _, it := range allWatched {
		if selYear != "all" {
			if len(it.WatchedAt) < 4 || it.WatchedAt[:4] != selYear {
				continue
			}
		}

		stats.PeriodWatched++
		stats.Timeline = append(stats.Timeline, it)

		mt := strings.ToLower(strings.TrimSpace(it.MediaType))
		if mt == "" || mt == "movie" {
			stats.MovieWatched++
		} else {
			stats.TVWatched++
		}

		if len(it.WatchedAt) >= 7 {
			if idx, ok := monthIndex[it.WatchedAt[:7]]; ok {
				stats.MonthlyCounts[idx].Count++
			}
		}

		if it.Rating > 0 {
			doubanSum += it.Rating
			doubanCnt++
		}
		if it.PersonalRating > 0 {
			personalSum += it.PersonalRating
			personalCnt++
		}

		genres := it.Genres
		regions := it.Regions
		if len(genres) == 0 || len(regions) == 0 {
			parsedGenres, parsedRegions := parseSubtitleGenresAndRegions(it.Subtitle)
			if len(genres) == 0 {
				genres = parsedGenres
			}
			if len(regions) == 0 {
				regions = parsedRegions
			}
		}
		for _, g := range genres {
			g = strings.TrimSpace(g)
			if g != "" {
				genreCounts[g]++
			}
		}
		for _, r := range regions {
			r = normalizeRegionLabel(r)
			if r != "" {
				regionCounts[r]++
			}
		}

		if dec := classifyReleaseDecade(it.Year); dec != "" {
			decadeCounts[dec]++
		}
	}

	if doubanCnt > 0 {
		stats.AvgDoubanRating = math.Round((doubanSum/float64(doubanCnt))*10) / 10
	}
	if personalCnt > 0 {
		stats.PersonalRatedCnt = personalCnt
		stats.AvgPersonalRating = math.Round((personalSum/float64(personalCnt))*10) / 10
	}

	stats.TopGenres = topBuckets(genreCounts, 8)
	stats.TopRegions = topBuckets(regionCounts, 8)
	stats.ReleaseDecades = orderDecadeBuckets(decadeCounts)

	return stats, nil
}

func effectiveWatchedDate(it WatchlistItem) string {
	if d := normalizeWatchedDate(it.WatchedAt); d != "" {
		return d
	}
	if it.UpdatedAt > 0 {
		return time.Unix(it.UpdatedAt, 0).Format("2006-01-02")
	}
	return ""
}

func parseSubtitleGenresAndRegions(subtitle string) (genres []string, regions []string) {
	if strings.TrimSpace(subtitle) == "" {
		return nil, nil
	}
	seenG := map[string]bool{}
	seenR := map[string]bool{}

	// 兼容 "2026 / 美国 英国 / 剧情 科幻 悬疑 / 导演" 与 "美国 · 科幻" 两种格式
	segs := strings.FieldsFunc(subtitle, func(r rune) bool {
		return r == '/' || r == '·' || r == '|' || r == ',' || r == '，'
	})
	for _, seg := range segs {
		for _, tok := range strings.Fields(seg) {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if knownGenreTokens[tok] && !seenG[tok] {
				seenG[tok] = true
				genres = append(genres, tok)
			}
			if knownRegionTokens[tok] {
				norm := normalizeRegionLabel(tok)
				if !seenR[norm] {
					seenR[norm] = true
					regions = append(regions, norm)
				}
			}
		}
	}
	return genres, regions
}

func normalizeRegionLabel(r string) string {
	r = strings.TrimSpace(r)
	switch r {
	case "香港":
		return "中国香港"
	case "台湾":
		return "中国台湾"
	default:
		return r
	}
}

func classifyReleaseDecade(yearStr string) string {
	s := strings.TrimSpace(yearStr)
	if len(s) < 4 {
		return ""
	}
	yr, err := strconv.Atoi(s[:4])
	if err != nil || yr < 1900 || yr > 2100 {
		return ""
	}
	switch {
	case yr >= 2020:
		return "2020年代"
	case yr >= 2010:
		return "2010年代"
	case yr >= 2000:
		return "2000年代"
	case yr >= 1990:
		return "90年代"
	default:
		return "80年代及更早"
	}
}

func topBuckets(counts map[string]int, limit int) []BucketStat {
	if len(counts) == 0 {
		return []BucketStat{}
	}
	out := make([]BucketStat, 0, len(counts))
	for k, v := range counts {
		if v > 0 {
			out = append(out, BucketStat{Name: k, Count: v})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func orderDecadeBuckets(counts map[string]int) []BucketStat {
	order := []string{"2020年代", "2010年代", "2000年代", "90年代", "80年代及更早"}
	out := make([]BucketStat, 0, len(order))
	for _, label := range order {
		if c := counts[label]; c > 0 {
			out = append(out, BucketStat{Name: label, Count: c})
		}
	}
	return out
}
