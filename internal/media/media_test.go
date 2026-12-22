package media

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonHTTPResp(status int, body string) *http.Response {
	h := make(http.Header)
	h.Set("Content-Type", "application/json; charset=utf-8")
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir(), store.DefaultSettings("", false))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestCatalog14Categories(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))
	cats := svc.Catalog()

	wantIDs := []string{
		"movie_period_rank",
		"tv_period_rank",
		"movie_genre_rank",
		"tv_genre_rank",
		"movie_hot",
		"tv_drama",
		"movie_top250",
		"movie_showing",
		"maoyan_boxoffice",
		"movie_latest",
		"movie_top",
		"movie_underrated",
		"tv_variety",
		"bangumi_calendar",
	}
	if len(cats) != len(wantIDs) {
		t.Fatalf("Catalog len = %d, want %d", len(cats), len(wantIDs))
	}
	for i, want := range wantIDs {
		if cats[i].ID != want {
			t.Errorf("Catalog[%d].ID = %q, want %q", i, cats[i].ID, want)
		}
		if len(cats[i].Tags) == 0 || cats[i].DefaultTag == "" {
			t.Errorf("Catalog[%d] (%s) missing tags or default_tag", i, cats[i].ID)
		}
	}

	// 验证深拷贝防篡改
	cats[0].Tags[0] = "TAMPERED"
	fresh := svc.Catalog()
	if fresh[0].Tags[0] == "TAMPERED" {
		t.Fatalf("Catalog() leaked mutable internal slice")
	}
}

func TestBangumiRatingCountObjectAndSplitRouting(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st, netrouter.NewRouter(""))

	var directCalls, splitCalls atomic.Int32
	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		directCalls.Add(1)
		t.Errorf("Bangumi request unexpectedly used directDoer: %s", req.URL.String())
		return jsonHTTPResp(http.StatusInternalServerError, `{}`), nil
	})

	svc.splitDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		splitCalls.Add(1)
		switch req.URL.Path {
		case "/calendar":
			// 真实 Bangumi API：rating.count 是 {"1":2,"10":45,...} 分档对象，同时混合无评分条目测试 HideUnrated 与游标钳位
			return jsonHTTPResp(http.StatusOK, `[
				{
					"weekday": {"en": "Mon", "cn": "星期一", "id": 1},
					"items": [
						{
							"id": 390200,
							"name": "カウボーイビバップ",
							"name_cn": "星际牛仔",
							"air_date": "1998-10-23",
							"air_weekday": 1,
							"rating": {
								"total": 0,
								"score": 9.1,
								"count": {"1": 2, "2": 0, "8": 30, "9": 65, "10": 45}
							},
							"images": {"large": "http://lain.bgm.tv/pic/cover/l/c2/4c/253.jpg"}
						},
						{
							"id": 390201,
							"name": "未開分新番",
							"name_cn": "未开分新番",
							"air_date": "2026-10-05",
							"air_weekday": 1,
							"rating": {
								"total": 0,
								"score": 0,
								"count": {"1": 0, "10": 0}
							},
							"images": {"large": "http://lain.bgm.tv/pic/cover/l/00/01.jpg"}
						}
					]
				},
				{
					"weekday": {"en": "Fri", "cn": "星期五", "id": 5},
					"items": [
						{
							"id": 390202,
							"name": "葬送のフリーレン",
							"name_cn": "葬送的芙莉莲",
							"air_date": "2023-09-29",
							"air_weekday": 5,
							"rating": {"total": 88, "score": 8.9, "count": 88},
							"images": {"large": "https://lain.bgm.tv/pic/cover/l/00/02.jpg"}
						}
					]
				}
			]`), nil

		case "/v0/subjects/253":
			return jsonHTTPResp(http.StatusOK, `{
				"id": 253,
				"name": "カウボーイビバップ",
				"name_cn": "星际牛仔",
				"date": "1998-10-23",
				"eps": 26,
				"summary": "太空赏金猎人的浪漫冒险。",
				"images": {"large": "http://lain.bgm.tv/pic/cover/l/c2/4c/253_jJJj9.jpg"},
				"rating": {
					"rank": 4,
					"total": 0,
					"score": 9.1,
					"count": {"1": 60, "9": 6473, "10": 8965}
				},
				"tags": [{"name": "科幻", "count": 5000}, {"name": "太空歌剧", "count": 3200}],
				"infobox": [
					{"key": "中文名", "value": "星际牛仔"},
					{"key": "别名", "value": [{"v": "Cowboy Bebop"}, {"v": "宇宙牛仔"}]},
					{"key": "监督", "value": "渡边信一郎"}
				]
			}`), nil

		default:
			return jsonHTTPResp(http.StatusNotFound, `{"title":"Not Found"}`), nil
		}
	})

	ctx := context.Background()
	page, err := svc.Discover(ctx, DiscoverParams{
		Main:        "bangumi_calendar",
		Tag:         "全部",
		HideUnrated: true,
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("Discover bangumi_calendar failed: %v", err)
	}
	if directCalls.Load() != 0 || splitCalls.Load() == 0 {
		t.Fatalf("routing violation: direct=%d split=%d", directCalls.Load(), splitCalls.Load())
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 rated anime items, got %d", len(page.Items))
	}
	if page.Items[0].RatingCount != 142 {
		t.Errorf("expected bucket rating.count sum = 142, got %d", page.Items[0].RatingCount)
	}
	if page.Items[0].PosterURL != "https://lain.bgm.tv/pic/cover/l/c2/4c/253.jpg" {
		t.Errorf("expected clean https poster URL, got %q", page.Items[0].PosterURL)
	}

	// 子标签筛选：周五
	friPage, err := svc.Discover(ctx, DiscoverParams{Main: "bangumi_calendar", Tag: "周五"})
	if err != nil || len(friPage.Items) != 1 || friPage.Items[0].Title != "葬送的芙莉莲" {
		t.Fatalf("Friday filter mismatch: err=%v items=%+v", err, friPage.Items)
	}

	// 极大 Start 钳位防越界 panic
	oobPage, err := svc.Discover(ctx, DiscoverParams{Main: "bangumi_calendar", Start: 99999, Limit: 20})
	if err != nil || len(oobPage.Items) != 0 || oobPage.HasMore {
		t.Fatalf("OOB Start clamp failed: err=%v page=%+v", err, oobPage)
	}

	// 测试带 bgm_ 前缀的详情查询 + 片单状态回填
	_, _ = st.UpsertWatchlist(store.WatchlistItem{
		MediaID: "253",
		Source:  "bangumi",
		Title:   "星际牛仔",
		Status:  "watched",
		Note:    "神作必收",
	})
	det, err := svc.GetDetail(ctx, "douban", "anime", "bgm_253")
	if err != nil {
		t.Fatalf("GetDetail bgm_253 failed: %v", err)
	}
	if det.Source != "bangumi" || det.ID != "253" {
		t.Errorf("expected source=bangumi id=253, got %s/%s", det.Source, det.ID)
	}
	if det.RatingCount != 15498 {
		t.Errorf("expected detail rating count 15498, got %d", det.RatingCount)
	}
	if !slices.Contains(det.Aliases, "Cowboy Bebop") {
		t.Errorf("expected Cowboy Bebop in aliases, got %v", det.Aliases)
	}
	if !slices.Contains(det.Directors, "渡边信一郎") {
		t.Errorf("expected director 渡边信一郎, got %v", det.Directors)
	}
	if det.WatchStatus != "watched" || det.WatchNote != "神作必收" {
		t.Errorf("watchlist hydration mismatch: status=%q note=%q", det.WatchStatus, det.WatchNote)
	}
}

func TestPathTraversalAndInvalidIDBlocked(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))
	var upstreamHits atomic.Int32
	blocker := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		upstreamHits.Add(1)
		return jsonHTTPResp(http.StatusOK, `{}`), nil
	})
	svc.directDoer = blocker
	svc.splitDoer = blocker

	maliciousIDs := []string{
		"",
		"../1292052",
		"../../etc/passwd",
		"1292052/../admin",
		"%2e%2e/1292052",
		"%2e%2e%2f1292052",
		"1292052%2fextra",
		"bgm_../253",
		"maoyan_123/456",
		"1292052?apikey=leak",
		"1292052#frag",
		"-1292052",
		"1292_052",
		strings.Repeat("9", 80),
	}

	for _, badID := range maliciousIDs {
		for _, src := range []string{"douban", "maoyan", "bangumi"} {
			if _, err := svc.GetDetail(context.Background(), src, "movie", badID); err == nil {
				t.Errorf("expected error for malicious ID %q (source=%s), got nil", badID, src)
			}
		}
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("malicious IDs must be rejected before any HTTP call, got %d hits", upstreamHits.Load())
	}
}

func TestMaoyanBoxOfficeHydrationAndDirectRouting(t *testing.T) {
	st := newTestStore(t)
	svc := NewService(st, netrouter.NewRouter(""))

	var moreCalledWith string
	var splitCalls atomic.Int32

	svc.splitDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		splitCalls.Add(1)
		return jsonHTTPResp(http.StatusInternalServerError, `{}`), nil
	})

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Referer") != "https://m.maoyan.com/" {
			t.Errorf("expected Maoyan referer, got %q", req.Header.Get("Referer"))
		}
		switch req.URL.Path {
		case "/ajax/movieOnInfoList":
			return jsonHTTPResp(http.StatusOK, `{
				"movieIds": [101, 102, 103],
				"movieList": [
					{
						"id": 101,
						"nm": "我不是药神",
						"img": "http://p1.meituan.net/w.h/movie/yaoshen.jpg",
						"sc": 9.6,
						"star": "徐峥,王传君",
						"rt": "2018-07-05",
						"showInfo": "今天200家影院放映"
					},
					{
						"id": 102,
						"nm": "缺海报与评分待补全片",
						"img": "",
						"sc": 0,
						"rt": "2026-05-01"
					}
				]
			}`), nil

		case "/ajax/moreComingList":
			moreCalledWith = req.URL.Query().Get("movieIds")
			return jsonHTTPResp(http.StatusOK, `{
				"coming": [
					{
						"id": 102,
						"nm": "缺海报与评分待补全片",
						"img": "https://p0.pipi.cn/w.h/mmdb/102_hd.jpg",
						"sc": 8.8,
						"star": "沈腾",
						"rt": "2026-05-01"
					},
					{
						"id": 103,
						"nm": "第三部票房热片",
						"img": "https://p0.pipi.cn/mmdb/103_hd.jpg",
						"sc": 9.0,
						"star": "吴京",
						"rt": "2026-06-01"
					}
				]
			}`), nil

		case "/ajax/detailmovie":
			return jsonHTTPResp(http.StatusOK, `{
				"detailMovie": {
					"id": 101,
					"nm": "我不是药神",
					"enm": "Dying To Survive",
					"img": "http://p1.meituan.net/w.h/movie/yaoshen.jpg",
					"cat": "剧情,喜剧",
					"src": "中国大陆",
					"pubDesc": "2018-07-05中国大陆上映",
					"dur": 117,
					"sc": 9.6,
					"snum": 2762996,
					"dra": "<p>普通中年男子程勇的救赎故事。</p>",
					"dir": "文牧野",
					"star": "徐峥,王传君,周一围"
				}
			}`), nil
		default:
			return jsonHTTPResp(http.StatusNotFound, `{}`), nil
		}
	})

	ctx := context.Background()
	page, err := svc.Discover(ctx, DiscoverParams{
		Main:  "maoyan_boxoffice",
		Limit: 3,
	})
	if err != nil {
		t.Fatalf("Discover maoyan_boxoffice failed: %v", err)
	}
	if splitCalls.Load() != 0 {
		t.Fatalf("Maoyan must use DirectClient, got %d splitClient calls", splitCalls.Load())
	}
	if moreCalledWith != "102,103" {
		t.Errorf("expected moreComingList to hydrate missing poster/rating IDs '102,103', got %q", moreCalledWith)
	}
	if len(page.Items) != 3 {
		t.Fatalf("expected 3 hydrated maoyan items, got %d", len(page.Items))
	}
	if page.Items[0].PosterURL != "https://p1.meituan.net/464.644/movie/yaoshen.jpg" {
		t.Errorf("expected HD replaced poster URL, got %q", page.Items[0].PosterURL)
	}
	if page.Items[1].PosterURL != "https://p0.pipi.cn/464.644/mmdb/102_hd.jpg" || page.Items[1].Rating != 8.8 {
		t.Errorf("item 102 hydration failed: %+v", page.Items[1])
	}

	det, err := svc.GetDetail(ctx, "maoyan", "movie", "maoyan_101")
	if err != nil {
		t.Fatalf("GetDetail maoyan_101 failed: %v", err)
	}
	if det.OriginalTitle != "Dying To Survive" || det.Summary != "普通中年男子程勇的救赎故事。" {
		t.Errorf("unexpected maoyan detail: %+v", det)
	}
	if det.PosterURL != "https://p1.meituan.net/464.644/movie/yaoshen.jpg" {
		t.Errorf("unexpected maoyan detail poster: %q", det.PosterURL)
	}
}

func TestHideUnratedCursorAdvancementAndNoInfiniteLoop(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))

	// 构造 8 条上游流（每次请求 count=2，开启 HideUnrated 最多向前探测 4 页）：
	// 槽位 0: playlist 豆单广告
	// 槽位 1: 未评分电影 (rating=0)
	// 槽位 2: 未评分电影 (rating=0)
	// 槽位 3: 未评分电影 (rating=0)
	// 槽位 4: 高分电影 A (rating=8.6)
	// 槽位 5: 未评分电影 (rating=0)
	// 槽位 6: 高分电影 B (rating=9.1)  <-- 在此处凑满 Limit=2，游标必须精准停在 7！
	// 槽位 7: 高分电影 C (rating=8.9)  <-- 下一页 Start=7 必须能拿到它，绝不能丢失！
	stream := []string{
		`{"id":"pl1","title":"吸血鬼片单","type":"playlist","list_type":"ugc_doulist"}`,
		`{"id":"1001","title":"未映新片1","type":"movie","year":"2026","rating":{"value":0,"count":0}}`,
		`{"id":"1002","title":"未映新片2","type":"movie","year":"2026","rating":{"value":0,"count":0}}`,
		`{"id":"1003","title":"未映新片3","type":"movie","year":"2026","rating":{"value":0,"count":0}}`,
		`{"id":"2001","title":"高分佳作A","type":"movie","year":"2025","rating":{"value":8.6,"count":5000},"pic":{"large":"https://img3.doubanio.com/view/photo/m_ratio_poster/public/p2001.jpg"},"card_subtitle":"2025 / 中国大陆 / 剧情"}`,
		`{"id":"1004","title":"未映新片4","type":"movie","year":"2026","rating":{"value":0,"count":0}}`,
		`{"id":"2002","title":"高分佳作B","type":"movie","year":"2024","rating":{"value":9.1,"count":9000},"pic":{"large":"https://img3.doubanio.com/view/photo/m_ratio_poster/public/p2002.jpg"},"card_subtitle":"2024 / 中国大陆 / 悬疑"}`,
		`{"id":"2003","title":"高分佳作C","type":"movie","year":"2023","rating":{"value":8.9,"count":8000},"pic":{"large":"https://img3.doubanio.com/view/photo/m_ratio_poster/public/p2003.jpg"},"card_subtitle":"2023 / 中国大陆 / 科幻"}`,
	}

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		var start, count int
		_, _ = io.Copy(io.Discard, bytes.NewReader(nil))
		_ = json.Unmarshal([]byte(q.Get("start")), &start)
		_ = json.Unmarshal([]byte(q.Get("count")), &count)

		if start >= len(stream) {
			return jsonHTTPResp(http.StatusOK, `{"start":8,"count":2,"total":8,"items":[]}`), nil
		}
		end := start + count
		if end > len(stream) {
			end = len(stream)
		}
		body := `{"start":` + q.Get("start") + `,"count":` + q.Get("count") + `,"total":8,"items":[` + strings.Join(stream[start:end], ",") + `]}`
		return jsonHTTPResp(http.StatusOK, body), nil
	})

	ctx := context.Background()
	p1, err := svc.Discover(ctx, DiscoverParams{
		Main:        "movie_hot",
		Tag:         "华语",
		Start:       0,
		Limit:       2,
		HideUnrated: true,
	})
	if err != nil {
		t.Fatalf("page 1 discover failed: %v", err)
	}
	if len(p1.Items) != 2 || p1.Items[0].ID != "2001" || p1.Items[1].ID != "2002" {
		t.Fatalf("unexpected page 1 items: %+v", p1.Items)
	}
	if p1.NextStart != 7 || !p1.HasMore {
		t.Fatalf("expected NextStart=7 and HasMore=true, got NextStart=%d HasMore=%v", p1.NextStart, p1.HasMore)
	}

	// 翻到下一页 Start=7，验证精准拿到槽位 7 的高分佳作 C 并结束
	p2, err := svc.Discover(ctx, DiscoverParams{
		Main:        "movie_hot",
		Tag:         "华语",
		Start:       p1.NextStart,
		Limit:       2,
		HideUnrated: true,
	})
	if err != nil {
		t.Fatalf("page 2 discover failed: %v", err)
	}
	if len(p2.Items) != 1 || p2.Items[0].ID != "2003" || p2.HasMore {
		t.Fatalf("unexpected page 2 result: %+v", p2)
	}
}

func TestUpstreamErrorNeverPoisonsCache(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))
	var healthy atomic.Bool

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !healthy.Load() {
			// 模拟上游返回 HTTP 200 但包体是风控错误 JSON（绝不能写入缓存！）
			return jsonHTTPResp(http.StatusOK, `{"code": 1287, "msg": "rate_limit_exceeded"}`), nil
		}
		if strings.Contains(req.URL.Path, "subject_collection") {
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"subject_collection_items": [
					{"id": "1292052", "title": "肖申克的救赎", "year": "1994", "rating": {"value": 9.7, "count": 3000000}, "cover": {"url": "https://img3.doubanio.com/view/photo/m_ratio_poster/public/p480747492.jpg"}, "card_subtitle": "1994 / 美国 / 剧情 犯罪"}
				]
			}`), nil
		}
		return jsonHTTPResp(http.StatusOK, `{
			"id": "1292052", "title": "肖申克的救赎", "original_title": "The Shawshank Redemption",
			"aka": ["月黑高飞(港)", "刺激1995(台)"], "year": "1994", "intro": "希望让人自由。",
			"rating": {"value": 9.7, "count": 3000000},
			"genres": ["剧情", "犯罪"], "countries": ["美国"], "durations": ["142分钟"],
			"directors": [{"name": "弗兰克·德拉邦特"}], "actors": [{"name": "蒂姆·罗宾斯"}]
		}`), nil
	})

	ctx := context.Background()
	if _, err := svc.Discover(ctx, DiscoverParams{Main: "movie_top250"}); err == nil {
		t.Fatalf("expected error when upstream returns HTTP 200 with error code")
	}
	if _, err := svc.GetDetail(ctx, "douban", "movie", "1292052"); err == nil {
		t.Fatalf("expected detail error when upstream returns HTTP 200 with error code")
	}

	// 上游恢复后不传 Refresh: true，若此前错误被误缓存则会继续失败或返回脏空数据
	healthy.Store(true)
	page, err := svc.Discover(ctx, DiscoverParams{Main: "movie_top250"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Badge != "TOP 1" {
		t.Fatalf("cache was poisoned or top250 parse failed: err=%v page=%+v", err, page)
	}
	det, err := svc.GetDetail(ctx, "douban", "movie", "1292052")
	if err != nil || det.OriginalTitle != "The Shawshank Redemption" {
		t.Fatalf("detail cache was poisoned: err=%v det=%+v", err, det)
	}
	if !slices.Contains(det.Aliases, "月黑高飞") || !slices.Contains(det.Aliases, "The Shawshank Redemption") {
		t.Errorf("expected cleaned aliases without regional suffix, got %v", det.Aliases)
	}
}

func TestBilingualAndPinyinSuggestAndResolveAliases(t *testing.T) {
	st := newTestStore(t)
	_ = st.RecordSearch("星际迷航", 18)

	svc := NewService(st, netrouter.NewRouter(""))
	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/j/subject_suggest":
			q := req.URL.Query().Get("q")
			switch q {
			case "星际穿越":
				return jsonHTTPResp(http.StatusOK, `[
					{"id":"1889243","title":"星际穿越","sub_title":"Interstellar","year":"2014","episode":"","img":"https://img3.doubanio.com/view/photo/s_ratio_poster/public/p2614988097.jpg","type":"movie"},
					{"id":"cel1","title":"克里斯托弗·诺兰","sub_title":"Christopher Nolan","type":"celebrity"}
				]`), nil
			case "无人生还":
				return jsonHTTPResp(http.StatusOK, `[
					{"id":"25839052","title":"无人生还","sub_title":"And Then There Were None","year":"2015","episode":"3","img":"https://img9.doubanio.com/view/photo/s_ratio_poster/public/p2302407696.jpg","type":"movie"}
				]`), nil
			default:
				return jsonHTTPResp(http.StatusOK, `[]`), nil
			}

		case "/ajax/search":
			kw := req.URL.Query().Get("kw")
			if kw == "xingjichuanyue" || kw == "星际穿越" {
				return jsonHTTPResp(http.StatusOK, `{
					"movies": {
						"list": [
							{
								"id": 78341,
								"nm": "星际穿越",
								"enm": "Interstellar",
								"movieAlias": "星际启示录(港)",
								"img": "https://p0.pipi.cn/mmdb/interstellar.jpg",
								"cat": "剧情,科幻,冒险",
								"pubDesc": "2014-11-12中国大陆上映",
								"movieType": 0
							}
						]
					}
				}`), nil
			}
			return jsonHTTPResp(http.StatusOK, `{}`), nil

		case "/main/suggest":
			term := req.URL.Query().Get("term")
			if term == "wurenshenghuan" {
				return jsonHTTPResp(http.StatusOK, `{"code":0,"result":{"tag":[{"value":"无人生还","name":"无人生还"}]}}`), nil
			}
			return jsonHTTPResp(http.StatusOK, `{"code":0,"result":{"tag":[]}}`), nil

		default:
			return jsonHTTPResp(http.StatusOK, `{}`), nil
		}
	})

	ctx := context.Background()

	// 1. 电影纯拼音：xingjichuanyue -> 星际穿越 + Interstellar + 星际启示录
	aliases1 := svc.ResolveAliases(ctx, "xingjichuanyue")
	if !slices.Contains(aliases1, "星际穿越") || !slices.Contains(aliases1, "Interstellar") {
		t.Fatalf("ResolveAliases(xingjichuanyue) = %v, want 星际穿越 and Interstellar", aliases1)
	}

	// 2. 剧集纯拼音：wurenshenghuan -> 无人生还 + And Then There Were None
	sug2, err := svc.Suggest(ctx, "wurenshenghuan", 5)
	if err != nil || len(sug2) == 0 {
		t.Fatalf("Suggest(wurenshenghuan) failed: err=%v sug=%+v", err, sug2)
	}
	if sug2[0].Title != "无人生还" || sug2[0].MediaType != "tv" {
		t.Errorf("expected 无人生还 (tv), got %+v", sug2[0])
	}
	aliases2 := svc.ResolveAliases(ctx, "wurenshenghuan")
	if !slices.Contains(aliases2, "无人生还") || !slices.Contains(aliases2, "And Then There Were None") {
		t.Fatalf("ResolveAliases(wurenshenghuan) = %v, want 无人生还 and And Then There Were None", aliases2)
	}

	// 3. 中文搜词融合本地历史 + 双源合并（且过滤掉 celebrity 影人）
	sug3, err := svc.Suggest(ctx, "星际", 10)
	if err != nil {
		t.Fatalf("Suggest(星际) failed: %v", err)
	}
	hasHistory := false
	for _, s := range sug3 {
		if s.Source == "history" && s.Title == "星际迷航" {
			hasHistory = true
		}
		if s.Title == "克里斯托弗·诺兰" {
			t.Errorf("celebrity item must be filtered out from media suggestions")
		}
	}
	if !hasHistory {
		t.Errorf("expected local history item 星际迷航 in suggestions: %+v", sug3)
	}

	// 4. HotSeedKeywords 返回充足纯网络/兜底热词，且绝不混入个人本地搜索历史（如 "星际迷航"）
	seeds := svc.HotSeedKeywords(ctx, 8)
	if len(seeds) != 8 || slices.Contains(seeds, "星际迷航") {
		t.Errorf("expected 8 pure network/seed keywords without local history '星际迷航', got: %v", seeds)
	}
}

func TestDoubanAllCategoriesAndFiltersDispatch(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Referer") == "" {
			t.Errorf("missing Referer on Douban request %s", req.URL.String())
		}
		if strings.Contains(req.URL.Path, "/subject_collection/") {
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"subject_collection_items": [
					{"id": "3001", "title": "测试集合条目", "year": "2025", "rating": {"value": 8.4, "count": 1200}, "cover": {"url": "https://qnmob3-sign.doubanio.com/view/photo/large/public/p2614988097.jpg?sa_cv=expired"}, "card_subtitle": "2025 / 中国大陆 / 剧情"}
				]
			}`), nil
		}
		if strings.Contains(req.URL.Path, "/recommend") {
			u, _ := url.QueryUnescape(req.URL.RawQuery)
			_ = u
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"items": [
					{"id": "3002", "title": "测试筛选条目", "type": "movie", "year": "2024", "rating": {"value": 8.7, "count": 3400}, "pic": {"large": "https://img1.doubanio.com/view/photo/m_ratio_poster/public/p3002.jpg"}, "card_subtitle": "2024 / 日本 / 动画"}
				]
			}`), nil
		}
		return jsonHTTPResp(http.StatusNotFound, `{}`), nil
	})

	cases := []DiscoverParams{
		{Main: "movie_hot", Tag: "全部"},
		{Main: "movie_hot", Tag: "欧美", Genre: "科幻", Year: "2024", Sort: "S"},
		{Main: "movie_latest", Tag: "全部"},
		{Main: "movie_latest", Tag: "日本"},
		{Main: "movie_top", Tag: "全部"},
		{Main: "movie_top", Tag: "韩国"},
		{Main: "movie_underrated", Tag: "华语"},
		{Main: "tv_drama", Tag: "国产剧"},
		{Main: "tv_drama", Tag: "欧美剧", Genre: "悬疑", Sort: "R"},
		{Main: "tv_variety", Tag: "国内"},
		{Main: "tv_variety", Tag: "国外", Genre: "真人秀"},
		{Main: "movie_showing"},
		{Main: "movie_top250"},
		{Main: "movie_weekly"},
	}

	ctx := context.Background()
	for _, tc := range cases {
		page, err := svc.Discover(ctx, tc)
		if err != nil || len(page.Items) == 0 {
			t.Fatalf("Discover(%+v) failed: err=%v items=%d", tc, err, len(page.Items))
		}
		// 验证 qnmob 临时签名图床已被自动清洗为永久免签名 https://img1.doubanio.com/...
		if strings.Contains(page.Items[0].PosterURL, "qnmob") {
			t.Errorf("qnmob temporary signed URL was not normalized: %q", page.Items[0].PosterURL)
		}
	}
}

func TestAllUnrated4ProbesCursorProgressAndFallbacks(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))
	var probeHits atomic.Int32

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(req.URL.Path, "/subject_collection/movie_showing/items"):
			probeHits.Add(1)
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 2, "total": 20,
				"subject_collection_items": [
					{"id": "u1", "title": "未开分1", "rating": {"value": 0, "count": 0}},
					{"id": "u2", "title": "未开分2", "rating": {"value": 0, "count": 0}}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/movie/recommend"):
			// 模拟冷门佳片 Rexxar 报错，验证回退 /j/search_subjects
			return jsonHTTPResp(http.StatusBadGateway, `bad gateway`), nil

		case strings.Contains(req.URL.Path, "/j/search_subjects"):
			return jsonHTTPResp(http.StatusOK, `{
				"subjects": [
					{"id": "9001", "title": "经典冷门回退片", "rate": "8.5", "cover": "https://img2.doubanio.com/view/photo/s_ratio_poster/public/p9001.jpg", "is_new": true}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/j/subject_suggest"):
			return jsonHTTPResp(http.StatusServiceUnavailable, `unavailable`), nil

		case strings.Contains(req.URL.Path, "/search/weixin"):
			return jsonHTTPResp(http.StatusOK, `{
				"items": [
					{"layout": "subject", "target_type": "movie", "target": {"id": "777", "title": "微信回退影片", "year": "2020", "card_subtitle": "美国 / 科幻", "cover_url": "https://img1.doubanio.com/view/photo/l/public/p777.jpg"}}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/ajax/movieOnInfoList"):
			return jsonHTTPResp(http.StatusOK, `{"movieIds": [1, 2], "movieList": [{"id": 1, "nm": "A", "sc": 9.0}]}`), nil
		}
		return jsonHTTPResp(http.StatusNotFound, `{}`), nil
	})

	svc.splitDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/v0/subjects/999") {
			return jsonHTTPResp(http.StatusNotFound, `{"title":"Not Found"}`), nil
		}
		if strings.Contains(req.URL.Path, "/subject/999") {
			return jsonHTTPResp(http.StatusOK, `{
				"id": 999, "name": "Legacy Anime", "name_cn": "旧版接口回退番剧",
				"air_date": "2010-04-01", "eps_count": 12,
				"rating": {"score": 8.2, "count": {"8": 50, "9": 20}},
				"staff": [{"name_cn": "汤浅政明", "jobs": ["导演"]}],
				"crt": [{"name_cn": "主角", "actors": [{"name_cn": "花泽香菜"}]}]
			}`), nil
		}
		return jsonHTTPResp(http.StatusNotFound, `{}`), nil
	})

	ctx := context.Background()

	// 1. 连续未开分最多探测 4 页，且 NextStart 推进到 8（绝不原地卡在 0）
	unratedPage, err := svc.Discover(ctx, DiscoverParams{
		Main:        "movie_showing",
		Start:       0,
		Limit:       2,
		HideUnrated: true,
	})
	if err != nil {
		t.Fatalf("all-unrated discover failed: %v", err)
	}
	if probeHits.Load() != 4 {
		t.Errorf("expected max 4 upstream probes when HideUnrated=true, got %d", probeHits.Load())
	}
	if unratedPage.NextStart != 8 || !unratedPage.HasMore {
		t.Errorf("expected NextStart=8 and HasMore=true, got NextStart=%d HasMore=%v", unratedPage.NextStart, unratedPage.HasMore)
	}

	// 2. 猫眼极大 Start 钳位防切片越界
	maoyanOOB, err := svc.Discover(ctx, DiscoverParams{Main: "maoyan_boxoffice", Start: 99999, Limit: 20})
	if err != nil || len(maoyanOOB.Items) != 0 || maoyanOOB.HasMore {
		t.Errorf("maoyan OOB clamp failed: err=%v page=%+v", err, maoyanOOB)
	}

	// 3. 冷门佳片经典 search_subjects 回退
	fallbackPage, err := svc.Discover(ctx, DiscoverParams{Main: "movie_underrated", Tag: "全部"})
	if err != nil || len(fallbackPage.Items) != 1 || fallbackPage.Items[0].ID != "9001" {
		t.Errorf("classic search_subjects fallback failed: err=%v page=%+v", err, fallbackPage)
	}

	// 4. 微信联想回退 + 空词历史联想
	wxSug, err := svc.Suggest(ctx, "微信回退", 5)
	if err != nil || len(wxSug) == 0 || wxSug[0].MediaID != "777" {
		t.Errorf("weixin suggest fallback failed: err=%v sug=%+v", err, wxSug)
	}
	emptySug, err := svc.Suggest(ctx, "", 5)
	if err != nil || emptySug == nil {
		t.Errorf("empty query suggest failed: err=%v", err)
	}

	// 5. Bangumi 旧版 /subject/{id} 详情回退
	bgmLegacy, err := svc.GetDetail(ctx, "bangumi", "anime", "999")
	if err != nil || bgmLegacy.Title != "旧版接口回退番剧" || bgmLegacy.RatingCount != 70 {
		t.Errorf("bangumi legacy detail fallback failed: err=%v det=%+v", err, bgmLegacy)
	}

	// 6. mediaFlightGroup panic 恢复防死锁
	var fg mediaFlightGroup
	if _, err := fg.doBytes("panic-key", func() ([]byte, error) {
		panic("unexpected media parser panic")
	}); err == nil {
		t.Errorf("expected error from recovered panic in mediaFlightGroup")
	}
	val, err := fg.doBytes("panic-key", func() ([]byte, error) {
		return []byte("ok"), nil
	})
	if err != nil || string(val) != "ok" {
		t.Errorf("expected flight key to be cleaned up after panic, got val=%q err=%v", string(val), err)
	}
}

func TestResolveAliases_HomonymDisambiguationAndDetailEnrichment(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))

	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(req.URL.Path, "/j/subject_suggest"):
			// 豆瓣首选返回 2026 日本新片《冷藏》（联想仅给假名原名「チルド」）
			return jsonHTTPResp(http.StatusOK, `[
				{"id": "37425898", "title": "冷藏", "sub_title": "チルド", "year": "2026", "type": "movie", "img": "https://img3.doubanio.com/view/photo/s_ratio_poster/public/p2932201020.jpg"}
			]`), nil
		case strings.Contains(req.URL.Path, "/ajax/search"):
			// 猫眼返回 2010 同名老片《冷藏》（英文名 Cold Storage，与 2026 另一部《绿液惊魂 Cold Storage》撞名）
			return jsonHTTPResp(http.StatusOK, `{
				"movies": {
					"list": [
						{"id": 317969, "nm": "冷藏", "enm": "Cold Storage", "rt": "2010-01-01", "cat": "惊悚"}
					]
				}
			}`), nil
		case strings.Contains(req.URL.Path, "/rexxar/api/v2/movie/37425898"):
			// 豆瓣详情返回 2026《冷藏》真实的港台译名与国际英文片名
			return jsonHTTPResp(http.StatusOK, `{
				"id": "37425898",
				"title": "冷藏",
				"original_title": "チルド",
				"aka": ["全家就弑你家(台)", "AnyMart"],
				"year": "2026"
			}`), nil
		}
		return jsonHTTPResp(http.StatusNotFound, `{}`), nil
	})

	got := svc.ResolveAliases(context.Background(), "冷藏")

	// 1. 绝不能把 2010 同名异片的 "Cold Storage" 混入 2026《冷藏》别名组
	for _, a := range got {
		if strings.EqualFold(a, "Cold Storage") {
			t.Fatalf("homonym alias cross-contamination: 2010 'Cold Storage' leaked into 2026 '冷藏' aliases: %v", got)
		}
	}

	// 2. 必须自动通过豆瓣详情补齐港台译名「全家就弑你家」与英文名「AnyMart」，且排在假名「チルド」之前
	if !slices.Contains(got, "全家就弑你家") || !slices.Contains(got, "AnyMart") {
		t.Fatalf("expected detail-enriched aliases '全家就弑你家' and 'AnyMart', got %v", got)
	}
	idxCJK := slices.Index(got, "全家就弑你家")
	idxASC := slices.Index(got, "AnyMart")
	idxKana := slices.Index(got, "チルド")
	if idxKana >= 0 && (idxCJK > idxKana || idxASC > idxKana) {
		t.Errorf("expected CJK/ASCII aliases prioritized ahead of kana for PanSou secondary fetch, got %v", got)
	}
}

func TestNetworkTrending_PureNetworkIgnoresLocalHistory(t *testing.T) {
	st := newTestStore(t)
	// 故意向本地数据库写入高频搜索记录与个人想看片单，验证首页热点榜单绝不混入个人记录
	for range 20 {
		_ = st.RecordSearch("AnyMart", 50)
		_ = st.RecordSearch("本地测试搜索词", 10)
	}
	_, _ = st.UpsertWatchlist(store.WatchlistItem{
		MediaID: "999999",
		Source:  "douban",
		Title:   "本地私人想看条目",
		Status:  "want",
	})

	svc := NewService(st, netrouter.NewRouter(""))
	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(req.URL.Path, "/subject_collection/movie_real_time_hotest/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 10, "total": 2,
				"subject_collection_items": [
					{"id": "101", "title": "悲惨世界", "year": "2026", "rating": {"value": 8.4, "count": 9000}},
					{"id": "102", "title": "以他人之名", "year": "2026", "rating": {"value": 8.5, "count": 26000}}
				]
			}`), nil
		case strings.Contains(req.URL.Path, "/subject_collection/movie_showing/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 10, "total": 2,
				"subject_collection_items": [
					{"id": "102", "title": "以他人之名", "year": "2026", "rating": {"value": 8.5, "count": 26000}},
					{"id": "103", "title": "沧海琴声", "year": "2026", "rating": {"value": 8.0, "count": 3100}}
				]
			}`), nil
		case strings.Contains(req.URL.Path, "/subject_collection/movie_hot_gaia/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 10, "total": 2,
				"subject_collection_items": [
					{"id": "201", "title": "峡湾", "year": "2026", "rating": {"value": 8.0, "count": 5000}},
					{"id": "202", "title": "可能的爱", "year": "2026", "rating": {"value": 8.6, "count": 12000}}
				]
			}`), nil
		default:
			return jsonHTTPResp(http.StatusOK, `{"start":0,"count":0,"total":0,"subject_collection_items":[]}`), nil
		}
	})

	ctx := context.Background()
	realtime := svc.NetworkTrending(ctx, "realtime", 3)
	if len(realtime) != 3 {
		t.Fatalf("expected 3 realtime items, got %d: %+v", len(realtime), realtime)
	}
	if realtime[0].Keyword != "悲惨世界" || realtime[0].Rating != 8.4 || realtime[2].Keyword != "沧海琴声" {
		t.Errorf("unexpected realtime trending order/ratings: %+v", realtime)
	}

	popular := svc.NetworkTrending(ctx, "popular", 2)
	if len(popular) != 2 || popular[0].Keyword != "峡湾" || popular[1].Keyword != "可能的爱" {
		t.Errorf("unexpected popular trending items: %+v", popular)
	}

	for _, list := range [][]TrendingItem{realtime, popular} {
		for _, item := range list {
			if item.Keyword == "AnyMart" || item.Keyword == "本地测试搜索词" || item.Keyword == "本地私人想看条目" {
				t.Fatalf("local history/watchlist leaked into pure network trending: %+v", item)
			}
		}
	}
}

func TestPeriodAndGenreRankings_AllHorizonsAndFallback(t *testing.T) {
	svc := NewService(newTestStore(t), netrouter.NewRouter(""))
	svc.nowFunc = func() time.Time {
		return time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	}

	var failChart atomic.Bool
	svc.directDoer = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(req.URL.Path, "/j/chart/top_list"):
			if failChart.Load() {
				return jsonHTTPResp(http.StatusServiceUnavailable, `unavailable`), nil
			}
			return jsonHTTPResp(http.StatusOK, `[
				{
					"id": "3541415",
					"title": "盗梦空间",
					"cover_url": "https://img9.doubanio.com/view/photo/s_ratio_poster/public/p513344864.jpg",
					"actors": ["莱昂纳多·迪卡普里奥", "约瑟夫·高登-莱维特"],
					"release_date": "2010-09-01",
					"regions": ["美国", "英国"],
					"types": ["剧情", "科幻", "悬疑"],
					"score": "9.4",
					"vote_count": 2375000,
					"rank": 1
				}
			]`), nil

		case strings.Contains(req.URL.Path, "/subject_collection/movie_weekly_best/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"subject_collection_items": [
					{"id": "w1", "title": "周榜头名佳作", "year": "2026", "release_date": "12.15", "rating": {"value": 8.6, "count": 25000}, "card_subtitle": "2026 / 法国 / 剧情"}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/subject_collection/movie_showing/items"),
			strings.Contains(req.URL.Path, "/subject_collection/movie_hot_gaia/items"),
			strings.Contains(req.URL.Path, "/subject_collection/movie_latest/items"):
			// 同时包含近 30 天（12.10，共 13 条满足月榜阈值）、近半年（08.15）与上一年（2025-05.01）样本，严格检验月榜与半年榜窗口边界
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 50, "total": 15,
				"subject_collection_items": [
					{"id": "m01", "title": "十二月热映大片A", "year": "2026", "release_date": "12.10", "rating": {"value": 8.5, "count": 60000}, "card_subtitle": "2026 / 西班牙 / 悬疑"},
					{"id": "m02", "title": "十二月热映新片B", "year": "2026", "release_date": "12.04", "rating": {"value": 8.4, "count": 70000}, "card_subtitle": "2026 / 法国 / 历史"},
					{"id": "m03", "title": "十二月口碑片03", "year": "2026", "release_date": "12.01", "rating": {"value": 8.1, "count": 9000}},
					{"id": "m04", "title": "十一月末佳片04", "year": "2026", "release_date": "11.28", "rating": {"value": 7.9, "count": 8000}},
					{"id": "m05", "title": "十一月末佳片05", "year": "2026", "release_date": "11.26", "rating": {"value": 7.8, "count": 7500}},
					{"id": "m06", "title": "十一月末佳片06", "year": "2026", "release_date": "11.25", "rating": {"value": 7.7, "count": 7000}},
					{"id": "m07", "title": "十一月末佳片07", "year": "2026", "release_date": "11.24", "rating": {"value": 7.6, "count": 6500}},
					{"id": "m08", "title": "十一月末佳片08", "year": "2026", "release_date": "11.23", "rating": {"value": 7.5, "count": 6000}},
					{"id": "m09", "title": "十一月末佳片09", "year": "2026", "release_date": "11.22", "rating": {"value": 7.4, "count": 5500}},
					{"id": "m10", "title": "十一月末佳片10", "year": "2026", "release_date": "11.21", "rating": {"value": 7.3, "count": 5000}},
					{"id": "m11", "title": "十一月末佳片11", "year": "2026", "release_date": "11.20", "rating": {"value": 7.2, "count": 4500}},
					{"id": "m12", "title": "十一月末佳片12", "year": "2026", "release_date": "11.19", "rating": {"value": 7.1, "count": 4000}},
					{"id": "h01", "title": "八月暑期档巨制", "year": "2026", "release_date": "08.11", "rating": {"value": 8.8, "count": 900000}, "card_subtitle": "2026 / 中国大陆 / 剧情"},
					{"id": "old25", "title": "去年春季老片", "year": "2025", "release_date": "04.10", "rating": {"value": 9.1, "count": 500000}}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/subject_collection/tv_chinese_best_weekly/items"),
			strings.Contains(req.URL.Path, "/subject_collection/tv_global_best_weekly/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"subject_collection_items": [
					{"id": "tvw1", "title": "口碑剧集周榜冠军", "year": "2026", "rating": {"value": 9.2, "count": 15000}}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/year_ranks"):
			return jsonHTTPResp(http.StatusOK, `{
				"groups": [
					{
						"title": "2025年度榜单",
						"selected_collections": [
							{"id": "EC2025BEST", "name": "豆瓣2025评分最高电影"},
							{"id": "EC2025ACTOR", "name": "2025年度最受关注影人"}
						]
					}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/subject_collection/EC2025BEST/items"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 20, "total": 1,
				"subject_collection_items": [
					{"id": "y2025_1", "title": "2025官方年度最佳", "year": "2025", "rating": {"value": 8.9, "count": 180000}}
				]
			}`), nil

		case strings.Contains(req.URL.Path, "/recommend"):
			return jsonHTTPResp(http.StatusOK, `{
				"start": 0, "count": 50, "total": 2,
				"items": [
					{"id": "rec_high", "title": "高口碑大众经典", "type": "tv", "year": "2026", "rating": {"value": 9.4, "count": 320000}, "card_subtitle": "2026 / 中国大陆 / 悬疑"},
					{"id": "rec_tiny", "title": "极少人数冷僻条目", "type": "tv", "year": "2026", "rating": {"value": 9.5, "count": 25}, "card_subtitle": "2026 / 其他 / 悬疑"}
				]
			}`), nil
		}
		return jsonHTTPResp(http.StatusOK, `{"start":0,"count":0,"total":0,"subject_collection_items":[]}`), nil
	})

	ctx := context.Background()

	// 1. 豆瓣官方电影分类 Top 榜 (/j/chart/top_list) + s_ratio_poster 高清升级 + 回退保护
	scifiPage, err := svc.Discover(ctx, DiscoverParams{Main: "movie_genre_rank", Tag: "科幻", Limit: 10})
	if err != nil || len(scifiPage.Items) != 1 || scifiPage.Items[0].Badge != "TOP 1" {
		t.Fatalf("movie_genre_rank 科幻 failed: err=%v items=%+v", err, scifiPage.Items)
	}
	if !strings.Contains(scifiPage.Items[0].PosterURL, "/m_ratio_poster/") {
		t.Errorf("expected s_ratio_poster upgraded to m_ratio_poster, got %q", scifiPage.Items[0].PosterURL)
	}

	failChart.Store(true)
	fbPage, err := svc.Discover(ctx, DiscoverParams{Main: "movie_genre_rank", Tag: "悬疑", Limit: 10, Refresh: true})
	if err != nil || len(fbPage.Items) == 0 || fbPage.Items[0].Badge != "TOP 1" {
		t.Fatalf("movie_genre_rank fallback failed: err=%v items=%+v", err, fbPage.Items)
	}

	// 2. 剧集分类排行榜：综合评分与人数对数加权，32 万人评 9.4 分必须排在 25 人评 9.5 分之前
	tvGenre, err := svc.Discover(ctx, DiscoverParams{Main: "tv_genre_rank", Tag: "悬疑", Limit: 10})
	if err != nil || len(tvGenre.Items) < 2 {
		t.Fatalf("tv_genre_rank failed: err=%v items=%+v", err, tvGenre.Items)
	}
	if tvGenre.Items[0].ID != "rec_high" || tvGenre.Items[0].Badge != "TOP 1" {
		t.Errorf("expected high-vote classic ranked TOP 1 over 25-vote item, got %+v", tvGenre.Items)
	}

	// 3. 电影周期榜：周榜、月榜（严格近35天不含8月与去年）、半年榜（包含8月暑期巨制且排 TOP 1，不含去年春季）、年榜、2025年度官方榜
	mWeek, err := svc.Discover(ctx, DiscoverParams{Main: "movie_period_rank", Tag: "周榜", Limit: 10})
	if err != nil || len(mWeek.Items) == 0 || mWeek.Items[0].ID != "w1" || mWeek.Items[0].Badge != "TOP 1" {
		t.Fatalf("movie_period_rank 周榜 failed: err=%v items=%+v", err, mWeek.Items)
	}

	mMonth, err := svc.Discover(ctx, DiscoverParams{Main: "movie_period_rank", Tag: "月榜", Limit: 20})
	if err != nil || len(mMonth.Items) != 12 {
		t.Fatalf("movie_period_rank 月榜 expected 12 within-35d items, got err=%v len=%d", err, len(mMonth.Items))
	}
	for _, it := range mMonth.Items {
		if it.ID == "h01" || it.ID == "old25" {
			t.Errorf("movie_period_rank 月榜 leaked >35d item: %+v", it)
		}
	}

	mHalf, err := svc.Discover(ctx, DiscoverParams{Main: "movie_period_rank", Tag: "半年榜", Limit: 20})
	if err != nil || len(mHalf.Items) != 13 || mHalf.Items[0].ID != "h01" || mHalf.Items[0].Badge != "TOP 1" {
		t.Fatalf("movie_period_rank 半年榜 expected h01 at TOP 1 (total 13), got err=%v items=%+v", err, mHalf.Items)
	}

	mYear, err := svc.Discover(ctx, DiscoverParams{Main: "movie_period_rank", Tag: "年榜", Limit: 10})
	if err != nil || len(mYear.Items) == 0 {
		t.Fatalf("movie_period_rank 年榜 failed: err=%v", err)
	}

	m2025, err := svc.Discover(ctx, DiscoverParams{Main: "movie_period_rank", Tag: "2025年度", Limit: 10})
	if err != nil || len(m2025.Items) != 1 || m2025.Items[0].ID != "y2025_1" {
		t.Fatalf("movie_period_rank 2025年度 official year_ranks failed: err=%v items=%+v", err, m2025.Items)
	}

	// 4. 剧集周期榜全部周期与越界分页钳位 + 旧版 movie_weekly 向下兼容
	for _, tag := range []string{"周榜", "月榜", "半年榜", "年榜", "2025年度"} {
		tp, err := svc.Discover(ctx, DiscoverParams{Main: "tv_period_rank", Tag: tag, Limit: 10})
		if err != nil || len(tp.Items) == 0 {
			t.Fatalf("tv_period_rank(%s) failed: err=%v", tag, err)
		}
	}
	oob, err := svc.Discover(ctx, DiscoverParams{Main: "tv_period_rank", Tag: "周榜", Start: 9999, Limit: 10})
	if err != nil || len(oob.Items) != 0 || oob.HasMore {
		t.Errorf("expected OOB clamp on ranked pool, got err=%v page=%+v", err, oob)
	}
	legacyWeekly, err := svc.Discover(ctx, DiscoverParams{Main: "movie_weekly", Limit: 5})
	if err != nil || len(legacyWeekly.Items) == 0 {
		t.Errorf("expected legacy movie_weekly backward compatibility, got err=%v", err)
	}
}
