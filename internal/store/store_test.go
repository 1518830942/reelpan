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
