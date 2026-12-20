package imgproxy

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1518830942/reelpan/internal/netrouter"
)

type mockDoerFunc func(req *http.Request) (*http.Response, error)

func (f mockDoerFunc) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeHTTPResp(code int, contentType string, body []byte) *http.Response {
	h := make(http.Header)
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode:    code,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

var (
	sampleJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xFF, 0xD9}
	samplePNG  = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R'}
	sampleGIF  = []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	sampleWebP = []byte("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x000\x01\x00\x9d\x01*\x01\x00\x01\x00")
)

func TestSSRFAndWhitelist403(t *testing.T) {
	p, err := New(t.TempDir(), netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New proxy failed: %v", err)
	}

	blockedURLs := []string{
		"http://127.0.0.1/poster.jpg",
		"http://localhost:8080/poster.jpg",
		"http://[::1]/poster.jpg",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://192.168.1.1/router.png",
		"http://0x7f000001/secret.jpg",
		"http://2130706433/secret.jpg",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"https://evil.example.com/poster.jpg",
		"https://doubanio.com.evil.com/view/p1.jpg",
		"https://notdoubanio.com/view/p1.jpg",
	}

	for _, target := range blockedURLs {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy?url="+url.QueryEscape(target), nil)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("target %q expected 403 Forbidden, got %d", target, rec.Code)
		}
	}

	// 空 url 参数返回 400
	reqEmpty := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy", nil)
	recEmpty := httptest.NewRecorder()
	p.ServeHTTP(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusBadRequest {
		t.Errorf("empty url expected 400, got %d", recEmpty.Code)
	}
}

func TestDoubanImg9MirrorFallbackAndReferer(t *testing.T) {
	p, err := New(t.TempDir(), netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New proxy failed: %v", err)
	}

	var mu sync.Mutex
	var visitedHosts []string
	var capturedReferers []string

	p.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		visitedHosts = append(visitedHosts, req.URL.Host)
		capturedReferers = append(capturedReferers, req.Header.Get("Referer"))
		mu.Unlock()

		switch req.URL.Host {
		case "img9.doubanio.com":
			// 模拟 img9 返回 200 但内容为反爬 HTML 校验页（非图片）
			return makeHTTPResp(http.StatusOK, "text/html", []byte("<html><body>sec check</body></html>")), nil
		case "img1.doubanio.com":
			// 模拟 img1 偶发 502，验证继续轮询到 img2
			return makeHTTPResp(http.StatusBadGateway, "text/plain", []byte("bad gateway")), nil
		case "img2.doubanio.com":
			return makeHTTPResp(http.StatusOK, "image/jpeg", sampleJPEG), nil
		default:
			return makeHTTPResp(http.StatusNotFound, "text/plain", []byte("not found")), nil
		}
	})

	target := "https://img9.doubanio.com/view/photo/s_ratio_poster/public/p2302407696.jpg"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy?url="+url.QueryEscape(target), nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after mirror fallback, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), sampleJPEG) {
		t.Fatalf("unexpected image body bytes")
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("expected Content-Type image/jpeg, got %q", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Errorf("unexpected CSP header: %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("unexpected X-Content-Type-Options: %q", got)
	}

	wantHosts := []string{"img9.doubanio.com", "img1.doubanio.com", "img2.doubanio.com"}
	if len(visitedHosts) != len(wantHosts) {
		t.Fatalf("visited hosts = %v, want %v", visitedHosts, wantHosts)
	}
	for i, wh := range wantHosts {
		if visitedHosts[i] != wh {
			t.Errorf("visitedHosts[%d] = %q, want %q", i, visitedHosts[i], wh)
		}
		if capturedReferers[i] != "https://movie.douban.com/" {
			t.Errorf("referer[%d] = %q, want https://movie.douban.com/", i, capturedReferers[i])
		}
	}

	// 第二次请求同一个 img9 URL 必须直接命中缓存，不再触发任何上游请求，并支持 ETag 304
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected strong ETag header")
	}
	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy?url="+url.QueryEscape(target), nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	p.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}
	if len(visitedHosts) != 3 {
		t.Errorf("expected cached response without new upstream hits, got %d hits", len(visitedHosts))
	}
}

func TestSVGAndHTMLXSSBlockedAndNeverCached(t *testing.T) {
	p, err := New(t.TempDir(), netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New proxy failed: %v", err)
	}

	var calls atomic.Int32
	var serveValid atomic.Bool

	p.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if !serveValid.Load() {
			// 上游伪装成 image/png，但真实字节是 SVG XSS 载荷
			svgPayload := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" onload="alert(document.domain)"></svg>`)
			return makeHTTPResp(http.StatusOK, "image/png", svgPayload), nil
		}
		return makeHTTPResp(http.StatusOK, "image/png", samplePNG), nil
	})

	target := "https://p0.pipi.cn/mmdb/xss_probe.png"
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy?url="+url.QueryEscape(target), nil)
	rec1 := httptest.NewRecorder()
	p.ServeHTTP(rec1, req1)

	if rec1.Code != http.StatusBadGateway {
		t.Fatalf("SVG XSS payload must be blocked with 502, got %d", rec1.Code)
	}
	if strings.Contains(rec1.Body.String(), "<svg") {
		t.Fatalf("SVG payload leaked into response body!")
	}

	// 验证脏响应绝未被缓存：切换上游返回合法 PNG 后能立即拉取成功
	serveValid.Store(true)
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/image-proxy?url="+url.QueryEscape(target), nil)
	rec2 := httptest.NewRecorder()
	p.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after upstream fixed, got %d", rec2.Code)
	}
	if got := rec2.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("expected image/png, got %q", got)
	}
}

func TestRasterMagicAnd12ByteShortFtypBoundary(t *testing.T) {
	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantOK   bool
	}{
		{"jpeg", sampleJPEG, "image/jpeg", true},
		{"png", samplePNG, "image/png", true},
		{"gif", sampleGIF, "image/gif", true},
		{"webp", sampleWebP, "image/webp", true},
		// 精确 12 字节短 ftyp 盒：major_brand == "avif"
		{"avif_12byte_exact", []byte("\x00\x00\x00\x0cftypavif"), "image/avif", true},
		// 精确 12 字节短 ftyp 盒：major_brand == "isom"（MP4 视频而非图片，绝不可越界切片 [16:12]！）
		{"mp4_12byte_short_ftyp_no_panic", []byte("\x00\x00\x00\x0cftypisom"), "", false},
		// 11 字节截断 ftyp
		{"truncated_11byte_ftyp", []byte("\x00\x00\x00\x0cftypavi"), "", false},
		// 恶意伪造 boxSize=12 但总长 24 字节后跟 avif（小盒畸形越界诱饵）
		{"malformed_boxsize_12_with_trailing", []byte("\x00\x00\x00\x0cftypisom\x00\x00\x00\x00avif"), "", false},
		// 标准 24 字节 mif1 + compatible_brand avif
		{"avif_compatible_brand", []byte("\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1avif"), "image/avif", true},
		// 超大 0xFFFFFFFF boxSize 伪造（防 32 位整数溢出或越界读取）
		{"avif_huge_boxsize_clamped", []byte("\xff\xff\xff\xffftypmif1\x00\x00\x00\x00mif1avif"), "image/avif", true},
		// SVG / HTML
		{"svg_script", []byte("<svg onload=alert(1)>"), "", false},
		{"html_doc", []byte("<!DOCTYPE html><html></html>"), "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mime, ok := detectSafeRasterMIME(tc.data)
			if ok != tc.wantOK || mime != tc.wantMIME {
				t.Errorf("detectSafeRasterMIME(%s) = (%q, %v), want (%q, %v)", tc.name, mime, ok, tc.wantMIME, tc.wantOK)
			}
		})
	}
}

func TestRouteSplitDiskCacheAndMaxSize(t *testing.T) {
	dataDir := t.TempDir()
	p1, err := New(dataDir, netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New p1 failed: %v", err)
	}

	var directHits, splitHits atomic.Int32
	p1.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		directHits.Add(1)
		if req.Header.Get("Referer") != "https://m.maoyan.com/" {
			t.Errorf("expected Maoyan referer, got %q", req.Header.Get("Referer"))
		}
		// 测试超过 10 MiB 拦截
		if strings.Contains(req.URL.Path, "huge.jpg") {
			huge := make([]byte, maxImageBytes+128)
			copy(huge, sampleJPEG)
			return makeHTTPResp(http.StatusOK, "image/jpeg", huge), nil
		}
		return makeHTTPResp(http.StatusOK, "image/webp", sampleWebP), nil
	})
	p1.splitDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		splitHits.Add(1)
		return makeHTTPResp(http.StatusOK, "image/gif", sampleGIF), nil
	})

	// 1. 国内猫眼图床走 directDoer
	maoyanURL := "https://p0.pipi.cn/mmdb/poster1.webp"
	rec1 := httptest.NewRecorder()
	p1.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(maoyanURL), nil))
	if rec1.Code != http.StatusOK || directHits.Load() != 1 || splitHits.Load() != 0 {
		t.Fatalf("maoyan route mismatch: code=%d direct=%d split=%d", rec1.Code, directHits.Load(), splitHits.Load())
	}

	// 2. 海外 Bangumi 图床走 splitDoer
	bgmURL := "https://lain.bgm.tv/pic/cover/l/c2/4c/253.gif"
	rec2 := httptest.NewRecorder()
	p1.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(bgmURL), nil))
	if rec2.Code != http.StatusOK || splitHits.Load() != 1 {
		t.Fatalf("bangumi route mismatch: code=%d split=%d", rec2.Code, splitHits.Load())
	}

	// 3. 超过 10 MiB 的大图被安全拦截
	hugeURL := "https://p0.pipi.cn/mmdb/huge.jpg"
	recHuge := httptest.NewRecorder()
	p1.ServeHTTP(recHuge, httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(hugeURL), nil))
	if recHuge.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for oversized image, got %d", recHuge.Code)
	}

	// 4. 重建新实例 p2（空 L1 缓存），验证从 <dataDir>/imgcache 磁盘缓存直接恢复命中
	p2, err := New(dataDir, netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New p2 failed: %v", err)
	}
	p2.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("should hit disk cache instead of upstream!")
		return nil, nil
	})
	recDisk := httptest.NewRecorder()
	p2.ServeHTTP(recDisk, httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(maoyanURL), nil))
	if recDisk.Code != http.StatusOK || !bytes.Equal(recDisk.Body.Bytes(), sampleWebP) {
		t.Fatalf("disk cache hit failed: code=%d", recDisk.Code)
	}
}

func TestSingleflightPanicRecoveryNoDeadlock(t *testing.T) {
	p, err := New(t.TempDir(), netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New proxy failed: %v", err)
	}

	var shouldPanic atomic.Bool
	shouldPanic.Store(true)

	p.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		if shouldPanic.Load() {
			panic("simulated unexpected upstream panic")
		}
		return makeHTTPResp(http.StatusOK, "image/jpeg", sampleJPEG), nil
	})

	target := "https://img1.doubanio.com/view/photo/l/public/p99999.jpg"
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(target), nil)
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadGateway {
				t.Errorf("expected 502 on recovered panic, got %d", rec.Code)
			}
		}()
	}
	wg.Wait()

	// 恢复正常后再次请求同一 URL，验证 flight map 已清理、绝无残留死锁
	shouldPanic.Store(false)
	recOK := httptest.NewRecorder()
	p.ServeHTTP(recOK, httptest.NewRequest(http.MethodGet, "/img?url="+url.QueryEscape(target), nil))
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 after panic recovery, got %d", recOK.Code)
	}
}

func TestByteLRUEvictionHEADAndRedirectSSRF(t *testing.T) {
	// 1. 测试 byteLRU 按真实字节容量驱逐最旧项
	lru := newByteLRU(30)
	imgA := &cachedImage{data: make([]byte, 12), mime: "image/jpeg", etag: `"a"`}
	imgB := &cachedImage{data: make([]byte, 12), mime: "image/jpeg", etag: `"b"`}
	imgC := &cachedImage{data: make([]byte, 12), mime: "image/jpeg", etag: `"c"`}

	lru.put("a", imgA)
	lru.put("b", imgB)
	// 访问 a 使其成为最新，随后插入 c (12+12+12=36 > 30)，应驱逐 b 而保留 a 与 c
	if _, ok := lru.get("a"); !ok {
		t.Fatalf("expected key a in LRU")
	}
	lru.put("c", imgC)
	if _, ok := lru.get("b"); ok {
		t.Errorf("expected least recently used key b to be evicted")
	}
	if _, ok := lru.get("a"); !ok {
		t.Errorf("expected recently accessed key a to remain")
	}
	if _, ok := lru.get("c"); !ok {
		t.Errorf("expected newly inserted key c to remain")
	}

	// 2. 测试 HEAD 与 POST 方法处理
	p, err := New(t.TempDir(), netrouter.NewRouter(""))
	if err != nil {
		t.Fatalf("New proxy: %v", err)
	}
	p.directDoer = mockDoerFunc(func(req *http.Request) (*http.Response, error) {
		return makeHTTPResp(http.StatusOK, "image/png", samplePNG), nil
	})
	target := "https://img2.doubanio.com/view/photo/l/public/p100.png"

	recPost := httptest.NewRecorder()
	p.ServeHTTP(recPost, httptest.NewRequest(http.MethodPost, "/img?url="+url.QueryEscape(target), nil))
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 for POST, got %d", recPost.Code)
	}

	recHead := httptest.NewRecorder()
	p.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/img?url="+url.QueryEscape(target), nil))
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Errorf("expected HEAD 200 with empty body, got code=%d len=%d", recHead.Code, recHead.Body.Len())
	}

	// 3. 测试 CheckRedirect 二次防 SSRF 与白名单校验
	safeCli := wrapSafeRedirectClient(&http.Client{})
	via := []*http.Request{httptest.NewRequest(http.MethodGet, "https://img1.doubanio.com/a.jpg", nil)}

	ssrfReq, _ := http.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data", nil)
	if err := safeCli.CheckRedirect(ssrfReq, via); err == nil {
		t.Errorf("expected redirect to IMDS to be blocked")
	}
	evilReq, _ := http.NewRequest(http.MethodGet, "https://evil.example.org/a.jpg", nil)
	if err := safeCli.CheckRedirect(evilReq, via); err == nil {
		t.Errorf("expected redirect to non-whitelisted host to be blocked")
	}
	okReq, _ := http.NewRequest(http.MethodGet, "https://img3.doubanio.com/a.jpg", nil)
	if err := safeCli.CheckRedirect(okReq, via); err != nil {
		t.Errorf("expected redirect to whitelisted host to pass, got %v", err)
	}
}
