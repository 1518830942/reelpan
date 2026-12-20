package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	psconfig "pansou/config"
	psmodel "pansou/model"
	psutil "pansou/util"

	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

func openTestStore(t *testing.T, settings store.AppSettings) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir(), settings)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestCleanAndExtractLink_DirtyStickyChineseAndPasscodeRescue(t *testing.T) {
	cases := []struct {
		name      string
		rawURL    string
		ctxText   string
		wantKey   string
		wantDrive string
		wantURL   string
		wantPass  string
	}{
		{
			name:      "123pan percent-encoded sticky 提取码:ZY4K",
			rawURL:    "https://www.123912.com/s/pbeojv-hT2bh%E6%8F%90%E5%8F%96%E7%A0%81:ZY4K",
			wantKey:   "123:pbeojv-hT2bh",
			wantDrive: "123",
			wantURL:   "https://www.123912.com/s/pbeojv-hT2bh",
			wantPass:  "ZY4K",
		},
		{
			name:      "baidu raw UTF-8 sticky 提取码:yu66",
			rawURL:    "https://pan.baidu.com/s/1abcDEF提取码:yu66",
			wantKey:   "baidu:1abcDEF",
			wantDrive: "baidu",
			wantURL:   "https://pan.baidu.com/s/1abcDEF?pwd=yu66",
			wantPass:  "yu66",
		},
		{
			name:      "quark markdown closing parens and nearby passcode",
			rawURL:    "https://pan.quark.cn/s/987654abcdef)**",
			ctxText:   "夸克链接：https://pan.quark.cn/s/987654abcdef)** 提取码：q8w9 4K高码",
			wantKey:   "quark:987654abcdef",
			wantDrive: "quark",
			wantURL:   "https://pan.quark.cn/s/987654abcdef?pwd=q8w9",
			wantPass:  "q8w9",
		},
		{
			name:      "tianyi full-width parens sticky 访问码",
			rawURL:    "https://cloud.189.cn/web/share?code=AbCdEf123（访问码：t9y8）",
			wantKey:   "tianyi:AbCdEf123",
			wantDrive: "tianyi",
			wantURL:   "https://cloud.189.cn/t/AbCdEf123",
			wantPass:  "t9y8",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CleanAndExtractLink(tc.rawURL, tc.ctxText)
			if !ok {
				t.Fatalf("CleanAndExtractLink(%q) returned ok=false", tc.rawURL)
			}
			if got.CanonicalKey != tc.wantKey {
				t.Errorf("CanonicalKey = %q, want %q", got.CanonicalKey, tc.wantKey)
			}
			if got.DriveType != tc.wantDrive {
				t.Errorf("DriveType = %q, want %q", got.DriveType, tc.wantDrive)
			}
			if got.ShareURL != tc.wantURL {
				t.Errorf("ShareURL = %q, want %q", got.ShareURL, tc.wantURL)
			}
			if got.Passcode != tc.wantPass {
				t.Errorf("Passcode = %q, want %q", got.Passcode, tc.wantPass)
			}
		})
	}
}

func TestCrossMirrorCanonicalization_AllDrives(t *testing.T) {
	pairs := []struct {
		name    string
		urlA    string
		urlB    string
		wantKey string
	}{
		{
			name:    "123pan 123912 vs 123684",
			urlA:    "https://www.123912.com/s/pbeojv-hT2bh",
			urlB:    "https://123684.com/s/pbeojv-hT2bh.html",
			wantKey: "123:pbeojv-hT2bh",
		},
		{
			name:    "aliyun alipan vs aliyundrive",
			urlA:    "https://www.alipan.com/s/Xyz789Abc",
			urlB:    "https://www.aliyundrive.com/s/Xyz789Abc/folder/root",
			wantKey: "aliyun:Xyz789Abc",
		},
		{
			name:    "baidu /s/1xxx vs /share/init?surl=xxx",
			urlA:    "https://pan.baidu.com/s/1kL9mN0pQ",
			urlB:    "https://pan.baidu.com/share/init?surl=kL9mN0pQ&pwd=abcd",
			wantKey: "baidu:1kL9mN0pQ",
		},
		{
			name:    "quark pan.quark.cn vs pan.qoark.cn",
			urlA:    "https://pan.quark.cn/s/qkShare001",
			urlB:    "https://pan.qoark.cn/s/qkShare001",
			wantKey: "quark:qkShare001",
		},
		{
			name:    "tianyi /t/id vs /web/share?code=id",
			urlA:    "https://cloud.189.cn/t/tyCode888",
			urlB:    "https://cloud.189.cn/web/share?code=tyCode888",
			wantKey: "tianyi:tyCode888",
		},
		{
			name:    "uc drive.uc.cn vs fast.uc.cn",
			urlA:    "https://drive.uc.cn/s/uc998877",
			urlB:    "https://fast.uc.cn/s/uc998877",
			wantKey: "uc:uc998877",
		},
		{
			name:    "115 115.com vs 115cdn.com vs anxia.com",
			urlA:    "https://115.com/s/sw334455?password=aaaa",
			urlB:    "https://anxia.com/s/sw334455",
			wantKey: "115:sw334455",
		},
		{
			name:    "mobile caiyun.139 vs yun.139 fragment",
			urlA:    "https://caiyun.139.com/w/i/2n3m4k5j",
			urlB:    "https://yun.139.com/shareweb/#/w/i/2n3m4k5j",
			wantKey: "mobile:2n3m4k5j",
		},
		{
			name:    "xunlei & pikpak & magnet",
			urlA:    "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=Movie",
			urlB:    "magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01",
			wantKey: "magnet:abcdef0123456789abcdef0123456789abcdef01",
		},
	}

	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			a, okA := CleanAndExtractLink(tc.urlA, "")
			b, okB := CleanAndExtractLink(tc.urlB, "")
			if !okA || !okB {
				t.Fatalf("expected both links valid: okA=%v okB=%v", okA, okB)
			}
			if a.CanonicalKey != tc.wantKey || b.CanonicalKey != tc.wantKey {
				t.Fatalf("CanonicalKey mismatch: got %q and %q, want %q", a.CanonicalKey, b.CanonicalKey, tc.wantKey)
			}
		})
	}

	xl, ok := CleanAndExtractLink("https://pan.xunlei.com/s/VOabc123?pwd=xyzw", "")
	if !ok || xl.CanonicalKey != "xunlei:VOabc123" || xl.Passcode != "xyzw" {
		t.Fatalf("unexpected xunlei parse: %+v ok=%v", xl, ok)
	}
	pk, ok := CleanAndExtractLink("https://mypikpak.com/s/PKabc999", "")
	if !ok || pk.CanonicalKey != "pikpak:PKabc999" {
		t.Fatalf("unexpected pikpak parse: %+v ok=%v", pk, ok)
	}
}

func TestScoring_AudiobookDemotedBehindRemuxAndCollectionNoBorrow(t *testing.T) {
	plan := BuildQueryPlan("无人生还", []string{"And Then There Were None"})

	rawItems := []store.Resource{
		{
			CanonicalKey: "quark:audiobook1",
			Title:        "京师无人生还 多人精品有声剧 MP3全集",
			Description:  "喜马拉雅高分悬疑有声小说 全集音频",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/audiobook1",
		},
		{
			CanonicalKey: "quark:letbulletsfly",
			Title:        "让子弹飞 (2010) 4K BluRay REMUX 杜比视界 中字",
			Description:  "周末高分电影合集：1.让子弹飞 2.控方证人 3.无人生还 4.东方快车谋杀案",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/letbulletsfly",
		},
		{
			CanonicalKey: "quark:remux2015",
			Title:        "无人生还 (2015) 1080p BluRay REMUX 中英双字",
			Description:  "阿加莎·克里斯蒂经典悬疑英剧三集全",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/remux2015",
			Passcode:     "a1b2",
		},
		{
			CanonicalKey: "quark:irrelevant",
			Title:        "流浪地球2 4K HDR",
			Description:  "科幻巨制",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/irrelevant",
		},
	}

	var scored []store.Resource
	for _, it := range rawItems {
		if sc, keep := ScoreAndClassifyResource(it, plan); keep {
			scored = append(scored, sc)
		}
	}

	if len(scored) != 3 {
		t.Fatalf("expected irrelevant item dropped, got %d items", len(scored))
	}

	SortResources(scored, plan.AllowNonVideo)

	// 1. 《无人生还 1080p REMUX》必须是第 1 名且为 primary
	if scored[0].CanonicalKey != "quark:remux2015" || scored[0].MatchLevel != "primary" {
		t.Fatalf("expected remux2015 at rank #1 as primary, got %+v", scored[0])
	}

	// 2. 有声剧《京师无人生还》必须被扣减 45 分并排在《无人生还 1080p REMUX》之后
	var audioRes, bulletRes store.Resource
	for _, r := range scored {
		switch r.CanonicalKey {
		case "quark:audiobook1":
			audioRes = r
		case "quark:letbulletsfly":
			bulletRes = r
		}
	}
	if audioRes.Score >= scored[0].Score-30 {
		t.Errorf("expected audiobook heavily penalized, got audio=%d vs remux=%d", audioRes.Score, scored[0].Score)
	}

	// 3. 多片合集中的《让子弹飞》绝不可借分抢第 1 名，且必须标记为 mention（基础分封顶 <=52）
	if bulletRes.MatchLevel != "mention" {
		t.Errorf("expected 《让子弹飞》 MatchLevel='mention', got %q", bulletRes.MatchLevel)
	}
	if bulletRes.Score > 52 {
		t.Errorf("expected mention score capped <= 52, got %d", bulletRes.Score)
	}
	if scored[len(scored)-1].CanonicalKey != "quark:letbulletsfly" {
		t.Errorf("expected mention item folded at bottom, got last=%s", scored[len(scored)-1].CanonicalKey)
	}
}

func TestScoring_SequelAndSeasonCollectionRewrites(t *testing.T) {
	// 1. "沙丘 第二部" 命中 "沙丘2"
	dunePlan := BuildQueryPlan("沙丘 第二部", nil)
	duneItem := store.Resource{
		CanonicalKey: "aliyun:dune2",
		Title:        "沙丘2 Dune.Part.Two.2024.2160p.WEB-DL.HDR.中文字幕",
		DriveType:    "aliyun",
		ShareURL:     "https://www.alipan.com/s/dune2",
	}
	scoredDune, keep := ScoreAndClassifyResource(duneItem, dunePlan)
	if !keep || scoredDune.MatchLevel != "primary" || scoredDune.Score < 90 {
		t.Fatalf("expected '沙丘 第二部' to hit '沙丘2' as primary high score, got keep=%v level=%s score=%d",
			keep, scoredDune.MatchLevel, scoredDune.Score)
	}

	// 2. 单季查询 "权力的游戏 第八季" 兼容命中 "1-8季全" 与 "全8季"，而冲突单季 "第一季" 降级为 mention
	gotPlan := BuildQueryPlan("权力的游戏 第八季", []string{"Game of Thrones"})
	pack18, keep1 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "quark:got18",
		Title:        "权力的游戏 1-8季全 4K UHD 收藏版中英双字",
		DriveType:    "quark",
		ShareURL:     "https://pan.quark.cn/s/got18",
	}, gotPlan)
	if !keep1 || pack18.MatchLevel != "primary" {
		t.Fatalf("expected 1-8季全 matched as primary, got keep=%v level=%s score=%d", keep1, pack18.MatchLevel, pack18.Score)
	}

	packAll8, keep2 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "aliyun:gotall8",
		Title:        "Game.of.Thrones.S01-S08.1080p.BluRay",
		DriveType:    "aliyun",
		ShareURL:     "https://www.alipan.com/s/gotall8",
	}, gotPlan)
	if !keep2 || packAll8.MatchLevel != "primary" {
		t.Fatalf("expected S01-S08 matched via alias as primary, got keep=%v level=%s", keep2, packAll8.MatchLevel)
	}

	s1Conflict, keep3 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "baidu:gots1",
		Title:        "权力的游戏 第一季 1080P 中英字幕",
		DriveType:    "baidu",
		ShareURL:     "https://pan.baidu.com/s/1gots1",
	}, gotPlan)
	if !keep3 || s1Conflict.MatchLevel != "mention" {
		t.Fatalf("expected conflicting season 1 downgraded to mention, got keep=%v level=%s", keep3, s1Conflict.MatchLevel)
	}

	// 3. 主副标题冒号拆分 "F1：狂飙飞车" 命中 "F1 (2025) 4K"，且短词不误伤文件名 hash
	f1Plan := BuildQueryPlan("F1：狂飙飞车", nil)
	f1Hit, keepF1 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "quark:f12025",
		Title:        "F1 (2025) 2160p WEB-DL 中英双字",
		DriveType:    "quark",
		ShareURL:     "https://pan.quark.cn/s/f12025",
	}, f1Plan)
	if !keepF1 || f1Hit.MatchLevel != "primary" {
		t.Fatalf("expected F1 (2025) matched as primary, got keep=%v level=%s", keepF1, f1Hit.MatchLevel)
	}
	_, falseHit := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "quark:hash0f1a",
		Title:        "2025纪录片合集_0f1a9b.mkv",
		DriveType:    "quark",
		ShareURL:     "https://pan.quark.cn/s/hash0f1a",
	}, f1Plan)
	if falseHit {
		t.Fatalf("expected short ASCII 'F1' word boundary check to reject '0f1a9b'")
	}
}

func TestParseTelegramHTML_MultiMovieCollectionAndDirtyHref(t *testing.T) {
	sampleHTML := `
<!DOCTYPE html>
<html><body>
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="chanA/101">
    <a class="tgme_widget_message_photo_wrap" style="background-image:url('https://cdn.example.com/poster1.jpg')"></a>
    <div class="tgme_widget_message_text">
      <b>周末悬疑与喜剧精选合集</b><br>
      1. 让子弹飞 (2010) 4K REMUX 36.5GB<br>
      夸克：<a href="https://pan.quark.cn/s/bullet111">点击获取</a> 提取码：bf11<br><br>
      2. 无人生还 (2015) 1080p BluRay REMUX 中英双字 18.2GB<br>
      123云盘：<a href="https://www.123912.com/s/pbeojv-hT2bh%E6%8F%90%E5%8F%96%E7%A0%81:ZY4K">点此直达</a>
    </div>
    <div class="tgme_widget_message_footer">
      <a class="tgme_widget_message_date"><time datetime="2026-05-01T12:00:00+00:00"></time></a>
    </div>
  </div>
</div>
</body></html>`

	items := ParseTelegramHTML(sampleHTML, "chanA")
	if len(items) != 2 {
		t.Fatalf("expected 2 resources extracted from multi-movie post, got %d", len(items))
	}

	byKey := map[string]store.Resource{}
	for _, it := range items {
		byKey[it.CanonicalKey] = it
	}

	r1, ok1 := byKey["quark:bullet111"]
	if !ok1 {
		t.Fatalf("missing quark:bullet111")
	}
	if !strings.Contains(r1.Title, "让子弹飞") || strings.Contains(r1.Title, "无人生还") {
		t.Errorf("r1 title contaminated: %q", r1.Title)
	}
	if r1.Passcode != "bf11" {
		t.Errorf("r1 passcode = %q, want bf11", r1.Passcode)
	}

	r2, ok2 := byKey["123:pbeojv-hT2bh"]
	if !ok2 {
		t.Fatalf("missing 123:pbeojv-hT2bh")
	}
	if !strings.Contains(r2.Title, "无人生还") || strings.Contains(r2.Title, "让子弹飞") {
		t.Errorf("r2 title contaminated: %q", r2.Title)
	}
	if r2.ShareURL != "https://www.123912.com/s/pbeojv-hT2bh" {
		t.Errorf("r2 cleaned ShareURL = %q", r2.ShareURL)
	}
	if r2.Passcode != "ZY4K" {
		t.Errorf("r2 rescued Passcode = %q, want ZY4K", r2.Passcode)
	}
}

func TestEngineSearch_ProgressiveSSE_CrossDomainDedup_AndZeroResultNoCache(t *testing.T) {
	var failMode atomic.Bool
	failMode.Store(true) // 第一轮模拟断网故障 0 结果，验证绝不缓存 0 条

	mux := http.NewServeMux()
	mux.HandleFunc("/s/ch1", func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			http.Error(w, "upstream timeout", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// 故意返回无提取码、短标题的 123912 镜像链接 + alipan 链接 + 有声剧
		_, _ = io.WriteString(w, `
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="ch1/1">
    <div class="tgme_widget_message_text">
      无人生还<br>
      https://www.123912.com/s/pbeojv-hT2bh
    </div>
    <a class="tgme_widget_message_date"><time datetime="2026-05-01T10:00:00Z"></time></a>
  </div>
</div>
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="ch1/2">
    <div class="tgme_widget_message_text">
      京师无人生还 多人有声剧 MP3全集<br>
      https://pan.quark.cn/s/audio999
    </div>
    <a class="tgme_widget_message_date"><time datetime="2026-05-02T10:00:00Z"></time></a>
  </div>
</div>
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="ch1/3">
    <div class="tgme_widget_message_text">
      无人生还 (2015) 4K HDR<br>
      https://www.alipan.com/s/sameAliShare
    </div>
    <a class="tgme_widget_message_date"><time datetime="2026-05-02T11:00:00Z"></time></a>
  </div>
</div>`)
	})

	mux.HandleFunc("/s/ch2", func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			http.Error(w, "upstream timeout", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// 返回相同分享 ID 但位于 123684 域名且带粘连提取码和完整 REMUX 标题 + aliyundrive 镜像域名
		_, _ = io.WriteString(w, `
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="ch2/9">
    <div class="tgme_widget_message_text">
      无人生还 (2015) 1080p BluRay REMUX 中英双字 18.5GB<br>
      <a href="https://www.123684.com/s/pbeojv-hT2bh%E6%8F%90%E5%8F%96%E7%A0%81:ZY4K">123云盘下载</a>
    </div>
    <a class="tgme_widget_message_date"><time datetime="2026-05-03T10:00:00Z"></time></a>
  </div>
</div>
<div class="tgme_widget_message_wrap">
  <div class="tgme_widget_message" data-post="ch2/10">
    <div class="tgme_widget_message_text">
      无人生还 (2015) 4K HDR 杜比视界 特效中字 24GB<br>
      https://www.aliyundrive.com/s/sameAliShare
    </div>
    <a class="tgme_widget_message_date"><time datetime="2026-05-03T11:00:00Z"></time></a>
  </div>
</div>`)
	})

	mux.HandleFunc("/webhook", func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{
					"title":       "让子弹飞 (2010) 4K REMUX",
					"description": "经典电影合集（含让子弹飞、无人生还、控方证人）",
					"share_url":   "https://pan.baidu.com/share/init?surl=bullet888",
					"passcode":    "bd88",
				},
			},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := store.DefaultSettings("", false)
	cfg.BuiltinEngineEnabled = false
	cfg.TelegramChannels = []store.TelegramChannel{
		{ID: "ch1", Name: "@ch1", Enabled: true},
		{ID: "ch2", Name: "@ch2", Enabled: true},
	}
	cfg.CustomWebhook = store.CustomWebhookConfig{
		Enabled:     true,
		Name:        "测试源",
		URLTemplate: srv.URL + "/webhook?q={keyword}",
	}

	st := openTestStore(t, cfg)
	router := netrouter.NewRouter("")
	eng, err := New(st, router, Options{
		DataDir:              t.TempDir(),
		EnableEmbeddedPanSou: false,
	})
	if err != nil {
		t.Fatalf("New engine: %v", err)
	}
	defer eng.Close()

	eng.tgBaseURL = srv.URL + "/s"
	eng.httpClient = srv.Client()

	ctx := context.Background()

	// 第一轮：上游故障返回 0 条，绝不能把 0 条写进缓存！
	items0, stats0, err := eng.Search(ctx, SearchParams{Keyword: "无人生还"}, nil)
	if err != nil {
		t.Fatalf("Search on failure mode returned unexpected error: %v", err)
	}
	if len(items0) != 0 || stats0.Cached {
		t.Fatalf("expected 0 uncached items during outage, got len=%d cached=%v", len(items0), stats0.Cached)
	}

	// 恢复网络，不传 Refresh=true，直接再次检索必须立即拿到真实结果（证明 0 条未被缓存锁死！）
	failMode.Store(false)

	var mu sync.Mutex
	var events []StreamEvent
	items, stats, err := eng.Search(ctx, SearchParams{Keyword: "无人生还"}, func(ev StreamEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("Search after recovery failed: %v", err)
	}
	if stats.Cached {
		t.Fatalf("expected live search after 0-result outage, got Cached=true")
	}

	// 验证跨镜像去重：
	// 123912 + 123684 -> 合并为 1 条 (123:pbeojv-hT2bh)，且补全了提取码 ZY4K 和完整 REMUX 标题
	// alipan + aliyundrive -> 合并为 1 条 (aliyun:sameAliShare)
	// quark 有声剧 -> 1 条 (quark:audio999)
	// baidu 让子弹飞合集提及 -> 1 条 (baidu:1bullet888, mention)
	// 总计 4 条唯一资源！
	if len(items) != 4 {
		t.Fatalf("expected 4 deduplicated resources, got %d: %+v", len(items), items)
	}
	if stats.PrimaryCount != 3 || stats.MentionCount != 1 {
		t.Errorf("unexpected counts: primary=%d mention=%d", stats.PrimaryCount, stats.MentionCount)
	}

	// 验证排序：前两名必须是正片影视（阿里 4K HDR / 123 1080p REMUX），第 3 名是被扣分的 primary 有声剧，最后一名是 mention 《让子弹飞》
	if items[0].CanonicalKey != "aliyun:sameAliShare" && items[0].CanonicalKey != "123:pbeojv-hT2bh" {
		t.Errorf("expected real video movie at top, got %s (%s)", items[0].CanonicalKey, items[0].Title)
	}
	if items[2].CanonicalKey != "quark:audio999" {
		t.Errorf("expected penalized audiobook after real movies at index 2, got %s (%s)", items[2].CanonicalKey, items[2].Title)
	}
	if items[3].CanonicalKey != "baidu:1bullet888" || items[3].MatchLevel != "mention" {
		t.Errorf("expected mention 《让子弹飞》 at last index 3, got %s (level=%s)", items[3].CanonicalKey, items[3].MatchLevel)
	}

	// 验证 123 跨镜像合并后的提取码与长标题
	for _, it := range items {
		if it.CanonicalKey == "123:pbeojv-hT2bh" {
			if it.Passcode != "ZY4K" {
				t.Errorf("expected merged 123 passcode ZY4K, got %q", it.Passcode)
			}
			if !strings.Contains(it.Title, "REMUX") {
				t.Errorf("expected merged 123 richer title, got %q", it.Title)
			}
		}
	}

	// 验证 SSE 事件序列包含 items 和最终 done
	if len(events) < 2 || events[len(events)-1].Type != "done" {
		t.Fatalf("expected SSE events ending with 'done', got %d events", len(events))
	}

	// 模拟用户验活并收藏了 123 资源，再测试缓存命中回填最新验链与收藏状态 + DriveFilter 筛选
	id123 := store.ResourceIDFromCanonical("123:pbeojv-hT2bh")
	if err := st.UpdateResourceCheck(id123, "ok", "链接有效", "ZY4K", 1700000000); err != nil {
		t.Fatalf("UpdateResourceCheck: %v", err)
	}
	if _, err := st.SaveResource(id123, []string{"悬疑"}, "收藏备用"); err != nil {
		t.Fatalf("SaveResource: %v", err)
	}

	cached123, cachedStats, err := eng.Search(ctx, SearchParams{
		Keyword:     "无人生还",
		DriveFilter: "123",
	}, nil)
	if err != nil {
		t.Fatalf("cached filtered Search: %v", err)
	}
	if !cachedStats.Cached {
		t.Errorf("expected Cached=true on second search")
	}
	if len(cached123) != 1 || cached123[0].CheckStatus != "ok" || !cached123[0].Saved {
		t.Fatalf("expected hydrated CheckStatus='ok' and Saved=true from cache hit, got %+v", cached123)
	}

	// 测试 TestTelegramChannel 探测
	probeOK, err := eng.TestTelegramChannel(ctx, "@ch1", nil)
	if err != nil || !probeOK.OK {
		t.Fatalf("expected TestTelegramChannel ok, got probe=%+v err=%v", probeOK, err)
	}
	if _, err := eng.TestTelegramChannel(ctx, "bad channel!!", nil); err == nil {
		t.Errorf("expected invalid channel ID to return error")
	}
}

func TestBuildSearchCacheKey_CollisionFree(t *testing.T) {
	k1 := buildSearchCacheKey("a|b", []string{"c"})
	k2 := buildSearchCacheKey("a", []string{"b|c"})
	if k1 == k2 {
		t.Fatalf("length-prefixed cacheKey collided: %q == %q", k1, k2)
	}
	k3 := buildSearchCacheKey(" 沙丘2 ", []string{"Dune 2", "dune: part two"})
	k4 := buildSearchCacheKey("沙丘2", []string{"Dune: Part Two", "dune 2"})
	if k3 != k4 {
		t.Fatalf("expected normalized alias order to produce same cacheKey: %q != %q", k3, k4)
	}
}

func TestEmbeddedPanSouInitAndDynamicProxyRouting(t *testing.T) {
	dataDir := t.TempDir()
	st := openTestStore(t, store.DefaultSettings("http://127.0.0.1:7897", true))
	router := netrouter.NewRouter("http://127.0.0.1:7897")

	eng, err := New(st, router, Options{
		DataDir:              dataDir,
		EnableEmbeddedPanSou: true,
	})
	if err != nil {
		t.Fatalf("New with EnableEmbeddedPanSou=true failed: %v", err)
	}
	defer eng.Close()

	if eng.psService == nil || psconfig.AppConfig == nil {
		t.Fatalf("expected embedded PanSou service and AppConfig initialized")
	}

	proxyFn := psutil.ProxyFuncForTransport()

	// 国内网盘/资源站域名必须强制直连 (proxy == nil)
	domReq, _ := http.NewRequest(http.MethodGet, "https://www.alipan.com/s/abc123", nil)
	if pURL, err := proxyFn(domReq); err != nil || pURL != nil {
		t.Fatalf("expected domestic domain forced direct (nil), got proxy=%v err=%v", pURL, err)
	}

	// 海外 Telegram 域名必须走当前生效代理，且热切换代理无需重启立即生效
	tgReq, _ := http.NewRequest(http.MethodGet, "https://t.me/s/tgsearchers7", nil)
	p1, err := proxyFn(tgReq)
	if err != nil || p1 == nil || p1.String() != "http://127.0.0.1:7897" {
		t.Fatalf("expected overseas domain routed via 7897, got %v err=%v", p1, err)
	}

	if err := router.SetConfiguredProxy("socks5://127.0.0.1:10808"); err != nil {
		t.Fatalf("SetConfiguredProxy: %v", err)
	}
	p2, err := proxyFn(tgReq)
	if err != nil || p2 == nil || p2.String() != "socks5://127.0.0.1:10808" {
		t.Fatalf("expected hot-swapped proxy socks5://127.0.0.1:10808, got %v err=%v", p2, err)
	}
}

func TestConvertPanSouResponse_ResultsAndMergedByType(t *testing.T) {
	now := time.Date(2026, 5, 10, 8, 0, 0, 0, time.UTC)
	resp := psmodel.SearchResponse{
		Total: 2,
		Results: []psmodel.SearchResult{
			{
				UniqueID: "duoduo-1001",
				Title:    "沙丘2 4K合集",
				Content:  "1. 沙丘2 (2024) 2160p REMUX 55GB\nhttps://pan.quark.cn/s/duneRemux01 提取码：dr01",
				Datetime: now,
				Links: []psmodel.Link{
					{
						Type:      "quark",
						URL:       "https://pan.quark.cn/s/duneRemux01",
						Password:  "dr01",
						WorkTitle: "沙丘2 (2024) 2160p REMUX 55GB",
					},
				},
			},
		},
		MergedByType: psmodel.MergedLinks{
			"123": {
				{
					URL:      "https://www.123912.com/s/dune123Key%E6%8F%90%E5%8F%96%E7%A0%81:D24K",
					Note:     "沙丘 第二部 1080p 中英双字 12GB",
					Datetime: now,
					Source:   "plugin:wanou",
				},
			},
		},
	}

	out := convertPanSouResponse(resp)
	if len(out) != 2 {
		t.Fatalf("expected 2 converted resources, got %d", len(out))
	}
	if out[0].Passcode != "dr01" || out[0].SourceDisplay != "资源站 · duoduo" {
		t.Errorf("unexpected first resource: %+v", out[0])
	}
	if out[1].CanonicalKey != "123:dune123Key" || out[1].Passcode != "D24K" {
		t.Errorf("unexpected second resource: %+v", out[1])
	}
}

func TestKeywordBoundsAndExtensionEndpointSecurity(t *testing.T) {
	st := openTestStore(t, store.DefaultSettings("", false))
	eng, _ := New(st, netrouter.NewRouter(""), Options{DataDir: t.TempDir(), EnableEmbeddedPanSou: false})

	if _, _, err := eng.Search(context.Background(), SearchParams{Keyword: "   "}, nil); err == nil {
		t.Errorf("expected empty keyword rejected")
	}
	tooLong := strings.Repeat("影", 121)
	if _, _, err := eng.Search(context.Background(), SearchParams{Keyword: tooLong}, nil); err == nil {
		t.Errorf("expected >120 rune keyword rejected")
	}

	// 验证外部源地址护栏：放行合法公网与显式本机环回，阻断云元数据与内网段
	if _, isLoop, err := validateExtensionEndpoint("http://127.0.0.1:8888/api"); err != nil || !isLoop {
		t.Errorf("expected 127.0.0.1 loopback allowed, got isLoop=%v err=%v", isLoop, err)
	}
	for _, blocked := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://192.168.1.10:8888/api",
		"http://0x7f000001:8888/api",
		"ftp://example.com/feed",
	} {
		if _, _, err := validateExtensionEndpoint(blocked); err == nil {
			t.Errorf("expected unsafe endpoint %q blocked", blocked)
		}
	}
}

func TestExtractFileSizeIgnoresURLAndPromoNoise(t *testing.T) {
	if sz, lbl := ExtractFileSize("链接：https://pan.baidu.com/s/1x_99G-2b 免费领 99G 网盘空间"); sz != 0 || lbl != "" {
		t.Fatalf("expected 0 size for URL token + promo noise, got %d (%s)", sz, lbl)
	}
	if sz, lbl := ExtractFileSize("黑洞频率 (2000) 1080p REMUX", "大小：25.5G https://pan.baidu.com/s/1x_99G-2b"); sz <= 0 || lbl != "25.5 GB" {
		t.Fatalf("expected 25.5 GB, got %d (%s)", sz, lbl)
	}
}

func TestScoring_ForeignAliasConflictingChineseTitleAndSynopsisDemotion(t *testing.T) {
	// 故意同时传入碰撞英文名 "Cold Storage" 与真实别名，验证即便存在英文撞名也能精准拦截异名中文片《绿液惊魂》
	plan := BuildQueryPlan("冷藏", []string{"チルド", "全家就弑你家", "AnyMart", "Cold Storage"})

	// 1. 异名中文片《绿液惊魂 Cold Storage (2026)》必须被直接拦截，绝不能混入《冷藏》结果更不能排第一
	conflictRes := store.Resource{
		CanonicalKey: "baidu:conflict1",
		Title:        "绿液惊魂 Cold Storage (2026) 英法双语音轨外挂中字.MULTi.1080p.AMZN.WEB-DL.DDP5.1.H.264.Atmos.mkv（6.7G）",
		Description:  "绿液惊魂 Cold Storage (2026)",
		DriveType:    "baidu",
		ShareURL:     "https://pan.baidu.com/s/1conflict1",
		Passcode:     "a1b2",
	}
	if _, keep := ScoreAndClassifyResource(conflictRes, plan); keep {
		t.Fatalf("expected conflicting Chinese title '绿液惊魂 Cold Storage (2026)' to be rejected when searching '冷藏'")
	}

	// 2. 带字幕组或通用类型前缀的真实外文别名资源必须正常保留为 primary
	fansubAlias := store.Resource{
		CanonicalKey: "quark:anymart1",
		Title:        "【幻月字幕组】AnyMart.2026.1080p.WEB-DL.官方中字.mkv (4.2G)",
		DriveType:    "quark",
		ShareURL:     "https://pan.quark.cn/s/anymart1",
	}
	scAlias, keepAlias := ScoreAndClassifyResource(fansubAlias, plan)
	if !keepAlias || scAlias.MatchLevel != "primary" {
		t.Fatalf("expected fansub-prefixed foreign alias AnyMart kept as primary, got keep=%v level=%s", keepAlias, scAlias.MatchLevel)
	}

	// 3. 主词精准命中《[电影] 冷藏 (2026)》必须排在裸词《冷藏》与纯外文别名《AnyMart》之前
	richPrimary, ok1 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "baidu:chilled2026",
		Title:        "[电影] 冷藏 (2026) [日本 灵异 恐怖][染谷将太][官方中字]",
		DriveType:    "baidu",
		ShareURL:     "https://pan.baidu.com/s/1chilled2026",
		Passcode:     "1234",
	}, plan)
	barePrimary, ok2 := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "quark:bare",
		Title:        "冷藏",
		DriveType:    "quark",
		ShareURL:     "https://pan.quark.cn/s/bare",
	}, plan)
	if !ok1 || !ok2 {
		t.Fatalf("expected primary items kept")
	}
	if richPrimary.Score <= barePrimary.Score || richPrimary.Score <= scAlias.Score {
		t.Errorf("expected rich primary (%d) > bare primary (%d) and foreign alias (%d)", richPrimary.Score, barePrimary.Score, scAlias.Score)
	}

	// 4. 「简介: ...冷藏库...」长剧情摘要行严禁充当 primary 主片名，且合并时绝不能覆盖真实短片名
	synopsisItem, okSyn := ScoreAndClassifyResource(store.Resource{
		CanonicalKey: "115:syn1",
		Title:        "简介: 一名美女在浴缸内遇害身亡，巡查部长黑叶佑被派去调查临湾事件，结果在冷藏库内发现了14具尸体。",
		DriveType:    "115",
		ShareURL:     "https://115.com/s/swSyn1",
	}, plan)
	if !okSyn || synopsisItem.MatchLevel != "mention" || synopsisItem.Score > 52 {
		t.Errorf("expected synopsis pseudo-title demoted to mention (<=52), got keep=%v level=%s score=%d", okSyn, synopsisItem.MatchLevel, synopsisItem.Score)
	}

	merged := MergeResource(
		store.Resource{CanonicalKey: "115:syn1", Title: "临湾迷雾 (2024)"},
		store.Resource{CanonicalKey: "115:syn1", Title: "简介: 一名美女在浴缸内遇害身亡，结果在冷藏库内发现了14具尸体。"},
	)
	if merged.Title != "临湾迷雾 (2024)" {
		t.Errorf("expected real title preserved over long synopsis line, got %q", merged.Title)
	}
}
