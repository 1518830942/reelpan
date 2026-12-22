package store

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestStoreCRUDAndAntiWipeGuardrails(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, DefaultSettings("", true))
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer st.Close()

	// 1. 测试入库自动剥离 /api/v1/image-proxy 前缀
	wl, err := st.UpsertWatchlist(WatchlistItem{
		MediaID:   "1292052",
		Source:    "douban",
		MediaType: "movie",
		Title:     "肖申克的救赎",
		PosterURL: "http://192.168.1.10:8787/api/v1/image-proxy?url=https%3A%2F%2Fimg2.doubanio.com%2Fview%2Fphoto%2Fs_ratio_poster%2Fpublic%2Fp480747492.jpg",
		Status:    "want",
		Note:      "周末重温",
	})
	if err != nil {
		t.Fatalf("UpsertWatchlist: %v", err)
	}
	if wl.PosterURL != "https://img2.doubanio.com/view/photo/s_ratio_poster/public/p480747492.jpg" {
		t.Fatalf("expected stripped clean poster URL, got %s", wl.PosterURL)
	}

	// 2. 测试非法外部 JSON（如空对象 {}、package.json、{"version":1}）绝不会清空用户数据 (R-11)
	for _, badPayload := range []string{`{}`, `{"name":"web","version":"1.0.0"}`, `{"version":1}`} {
		if _, err := st.ImportBackup([]byte(badPayload), true); err == nil {
			t.Fatalf("expected ImportBackup to reject invalid payload %s", badPayload)
		}
	}
	list, _ := st.ListWatchlist("all")
	if len(list) != 1 {
		t.Fatalf("watchlist must remain intact after rejected backup import, got %d", len(list))
	}

	// 3. 测试修改配置自动失效旧的搜索快照缓存 (R-09)
	_ = st.SetCache("search:test", []byte(`{"total":0}`), 15*time.Minute)
	if _, ok := st.GetCache("search:test"); !ok {
		t.Fatal("expected cache hit before settings update")
	}
	cfg := st.GetSettings()
	cfg.ProxyURL = "http://127.0.0.1:7897"
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if _, ok := st.GetCache("search:test"); ok {
		t.Fatal("expected search cache to be invalidated on SaveSettings")
	}

	// 4. 测试并发资源入库与危险伪协议拦截
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := st.UpsertResourcesBatch([]Resource{
				{
					CanonicalKey: "baidu:1abc123",
					Title:        "无人生还 (2015) 1080p 蓝光中英双字",
					DriveType:    "baidu",
					ShareURL:     "https://pan.baidu.com/s/1abc123",
					Passcode:     "yu66",
					Source:       "pansou:plugin:dyyjpro",
				},
				{
					CanonicalKey: "bad:xss",
					Title:        "XSS",
					DriveType:    "other",
					ShareURL:     "javascript:alert(1)",
				},
			})
			if err != nil {
				t.Errorf("UpsertResourcesBatch: %v", err)
			}
		}(i)
	}
	wg.Wait()

	savedList, _ := st.SearchLocalResources([]string{"无人生还"}, "", 10)
	if len(savedList) != 1 {
		t.Fatalf("expected 1 safe resource, got %d", len(savedList))
	}
	if savedList[0].SourceDisplay != "资源站 · dyyjpro" {
		t.Fatalf("expected clean SourceDisplay without internal prefix, got %q", savedList[0].SourceDisplay)
	}

	// 5. 测试干净备份导出与还原
	bundle, err := st.ExportBackup()
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	raw, _ := json.Marshal(bundle)
	if _, err := st.ImportBackup(raw, true); err != nil {
		t.Fatalf("ImportBackup valid bundle: %v", err)
	}
}

func TestWatchlistDatesStatsAndBackup(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, DefaultSettings("", true))
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer st.Close()

	today := time.Now().Format("2006-01-02")
	curYear := time.Now().Format("2006")

	// 1. 标记为 watched 但不传 watched_at 时自动填当天，并裁剪 personal_rating 到 0~5
	it1, err := st.UpsertWatchlist(WatchlistItem{
		MediaID:        "1889243",
		Source:         "douban",
		MediaType:      "movie",
		Title:          "星际穿越",
		Year:           "2014",
		Rating:         9.4,
		Status:         "watched",
		PersonalRating: 8, // 应裁剪为 5
		Genres:         []string{"科幻", "剧情"},
		Regions:        []string{"美国", "英国"},
		Note:           "IMAX 震撼",
	})
	if err != nil {
		t.Fatalf("UpsertWatchlist it1: %v", err)
	}
	if it1.WatchedAt != today {
		t.Fatalf("expected auto watched_at=%s, got %q", today, it1.WatchedAt)
	}
	if it1.PersonalRating != 5 {
		t.Fatalf("expected clamped personal_rating=5, got %v", it1.PersonalRating)
	}

	// 2. 更新备注时不传 watched_at 应保留原观影日期
	it1Updated, err := st.UpsertWatchlist(WatchlistItem{
		MediaID:   "1889243",
		Source:    "douban",
		MediaType: "movie",
		Title:     "星际穿越",
		Year:      "2014",
		Rating:    9.4,
		Status:    "watched",
		Note:      "二刷依然震撼",
	})
	if err != nil {
		t.Fatalf("UpsertWatchlist preserve date: %v", err)
	}
	if it1Updated.WatchedAt != today {
		t.Fatalf("expected preserved watched_at=%s, got %q", today, it1Updated.WatchedAt)
	}

	// 3. 插入一条带自定义历史日期且从豆瓣 subtitle 自动解析类型/地区的旧格式剧集记录
	_, err = st.UpsertWatchlist(WatchlistItem{
		MediaID:        "26363254",
		Source:         "douban",
		MediaType:      "tv",
		Title:          "无人生还",
		Year:           "2015",
		Rating:         8.2,
		Subtitle:       "2015 / 英国 / 剧情 悬疑 犯罪 / 克雷格·比贝洛斯",
		Status:         "watched",
		WatchedAt:      "2024-06-15",
		PersonalRating: 4,
	})
	if err != nil {
		t.Fatalf("UpsertWatchlist it2: %v", err)
	}

	// 4. 插入一条「想看」记录，确认不会计入已看总数但会计入 WantCount
	_, err = st.UpsertWatchlist(WatchlistItem{
		MediaID:   "1291546",
		Source:    "douban",
		MediaType: "movie",
		Title:     "控方证人",
		Year:      "1957",
		Rating:    9.6,
		Status:    "want",
	})
	if err != nil {
		t.Fatalf("UpsertWatchlist want: %v", err)
	}

	// 5. 全量观影统计校验
	allStats, err := st.GetWatchStats("all")
	if err != nil {
		t.Fatalf("GetWatchStats all: %v", err)
	}
	if allStats.TotalWatched != 2 || allStats.PeriodWatched != 2 {
		t.Fatalf("expected total/period watched=2, got %d/%d", allStats.TotalWatched, allStats.PeriodWatched)
	}
	if allStats.MovieWatched != 1 || allStats.TVWatched != 1 || allStats.WantCount != 1 {
		t.Fatalf("unexpected breakdown: movie=%d tv=%d want=%d", allStats.MovieWatched, allStats.TVWatched, allStats.WantCount)
	}
	if allStats.ThisYearWatched != 1 || allStats.ThisMonthWatched != 1 {
		t.Fatalf("unexpected this year/month: %d/%d", allStats.ThisYearWatched, allStats.ThisMonthWatched)
	}
	if len(allStats.MonthlyCounts) != 12 {
		t.Fatalf("expected 12 monthly buckets, got %d", len(allStats.MonthlyCounts))
	}
	if len(allStats.Timeline) != 2 || allStats.Timeline[0].MediaID != "1889243" || allStats.Timeline[1].MediaID != "26363254" {
		t.Fatalf("expected timeline sorted desc by watched_at, got %+v", allStats.Timeline)
	}
	// subtitle 解析的 悬疑/英国 应进入 TopGenres/TopRegions
	foundGenre := false
	for _, g := range allStats.TopGenres {
		if g.Name == "剧情" && g.Count == 2 {
			foundGenre = true
		}
	}
	if !foundGenre {
		t.Fatalf("expected genre '剧情' count=2 from explicit+subtitle, got %+v", allStats.TopGenres)
	}

	// 6. 按年份筛选统计（2024 vs 当年）
	y2024, err := st.GetWatchStats("2024")
	if err != nil {
		t.Fatalf("GetWatchStats 2024: %v", err)
	}
	if y2024.PeriodWatched != 1 || y2024.TotalWatched != 2 || len(y2024.Timeline) != 1 || y2024.Timeline[0].WatchedAt != "2024-06-15" {
		t.Fatalf("unexpected 2024 stats: %+v", y2024)
	}
	if y2024.MonthlyCounts[5].Month != "2024-06" || y2024.MonthlyCounts[5].Count != 1 {
		t.Fatalf("expected 2024-06 count=1, got %+v", y2024.MonthlyCounts[5])
	}

	yCur, err := st.GetWatchStats(curYear)
	if err != nil {
		t.Fatalf("GetWatchStats %s: %v", curYear, err)
	}
	if yCur.PeriodWatched != 1 || yCur.Timeline[0].Title != "星际穿越" {
		t.Fatalf("unexpected %s stats: %+v", curYear, yCur)
	}

	// 7. 备份导出再全量还原后 watched_at / personal_rating / genres / regions 完整保留
	bundle, err := st.ExportBackup()
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	raw, _ := json.Marshal(bundle)
	if _, err := st.ImportBackup(raw, true); err != nil {
		t.Fatalf("ImportBackup: %v", err)
	}
	restored, err := st.GetWatchlistItem("douban", "26363254")
	if err != nil || restored == nil || restored.WatchedAt != "2024-06-15" || restored.PersonalRating != 4 {
		t.Fatalf("expected restored watched_at=2024-06-15 & personal_rating=4, got err=%v item=%+v", err, restored)
	}
}
