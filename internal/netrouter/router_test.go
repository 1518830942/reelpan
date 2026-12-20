package netrouter

import (
	"net/http"
	"net/netip"
	"net/url"
	"testing"
)

func TestDomesticSplitRouting(t *testing.T) {
	r := NewRouter("http://127.0.0.1:7897")

	domesticURLs := []string{
		"https://m.douban.com/rexxar/api/v2/movie",
		"https://img9.doubanio.com/view/photo/s_ratio_poster/public/p123.jpg",
		"https://p0.pipi.cn/mmdb/123.jpg",
		"https://pan.baidu.com/share/list",
		"https://drive-h.quark.cn/1/clouddrive/share",
		"https://api.aliyundrive.com/adrive/v3/share_link",
		"https://www.123912.com/b/api/share/get",
		"https://cloud.189.cn/api/open/share",
		"http://127.0.0.1:8888/api/health",
		"http://192.168.1.10:8787/api/v1/health",
	}
	for _, raw := range domesticURLs {
		u, _ := url.Parse(raw)
		proxy, err := r.ProxyForRequest(&http.Request{URL: u})
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", raw, err)
		}
		if proxy != nil {
			t.Fatalf("expected forced direct (Proxy: nil) for domestic URL %s, got %v", raw, proxy)
		}
	}

	overseasURLs := []string{
		"https://t.me/s/tgsearchers7?q=test",
		"https://api.bgm.tv/calendar",
		"https://ddys.io/search",
	}
	for _, raw := range overseasURLs {
		u, _ := url.Parse(raw)
		proxy, err := r.ProxyForRequest(&http.Request{URL: u})
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", raw, err)
		}
		if proxy == nil || proxy.String() != "http://127.0.0.1:7897" {
			t.Fatalf("expected proxy http://127.0.0.1:7897 for overseas URL %s, got %v", raw, proxy)
		}
	}
}

func TestSSRFProtection(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1/secret",
		"http://localhost:8080/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://0x7f000001/test",
		"http://2130706433/test",
		"file:///etc/passwd",
	}
	for _, raw := range blocked {
		if _, err := ValidatePublicHTTPURL(raw); err == nil {
			t.Fatalf("expected SSRF block for %s", raw)
		}
	}
	if !IsBlockedNonPublicAddr(netip.MustParseAddr("64:ff9b::127.0.0.1")) {
		t.Fatal("expected NAT64 loopback to be blocked")
	}
	if !IsBlockedNonPublicAddr(netip.MustParseAddr("::ffff:0:0:169.254.169.254")) {
		t.Fatal("expected SIIT IMDS to be blocked")
	}
}
