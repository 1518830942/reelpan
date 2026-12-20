package netrouter

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// domesticSuffixes 国内站点与网盘接口域名后缀表：一律强制直连（Proxy: nil），绝不走代理绕远。
var domesticSuffixes = []string{
	".cn",
	"douban.com", "doubanio.com",
	"maoyan.com", "meituan.net", "meituan.com", "pipi.cn",
	"baidu.com", "bdstatic.com",
	"quark.cn", "qoark.cn",
	"alipan.com", "aliyundrive.com", "alicdn.com",
	"123pan.com", "123pan.cn", "123684.com", "123865.com", "123912.com", "123592.com", "123685.com",
	"xunlei.com",
	"189.cn", "139.com", "10086.cn",
	"uc.cn",
	"115.com", "115cdn.com",
	"weibo.com", "weibo.cn", "sinaimg.cn",
	"qq.com", "gtimg.com", "bilibili.com", "hdslb.com",
	"lanzou.com", "lanzouv.com", "lanzoux.com", "lanzoui.com",
}

// IsDomesticHost 判断目标主机是否属于国内直连范围（含本机/局域网与全部国内影视/网盘域名）。
func IsDomesticHost(rawHost string) bool {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return true
		}
		return false
	}
	for _, suf := range domesticSuffixes {
		if strings.HasPrefix(suf, ".") {
			if strings.HasSuffix(host, suf) {
				return true
			}
			continue
		}
		if host == suf || strings.HasSuffix(host, "."+suf) {
			return true
		}
	}
	return false
}

// NormalizeProxyURL 校验并标准化代理地址（支持 http / https / socks5 / socks5h，留空表示自动检测）。
func NormalizeProxyURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "\r\n\t ") {
		return "", errors.New("代理地址不能包含空格或换行符")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("代理地址格式无效，请填写如 http://127.0.0.1:7897 或 socks5://127.0.0.1:7897")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		u.Scheme = strings.ToLower(u.Scheme)
	case "socks5", "socks5h":
		u.Scheme = "socks5"
	default:
		return "", fmt.Errorf("不支持的代理协议 %q（仅支持 http/https/socks5）", u.Scheme)
	}
	return u.String(), nil
}

// RedactProxyURL 脱敏展示代理地址中的账号密码，避免写入日志、健康接口或公开截图。
func RedactProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "(格式异常已隐藏)"
	}
	if u.User != nil {
		u.User = nil
		return u.String() + " (已隐藏凭据)"
	}
	return u.String()
}

// IsBlockedNonPublicAddr 拦截环回、私网、链路本地、CGNAT/云元数据（含阿里云 100.100.100.200 与 AWS 169.254.169.254）及 NAT64/SIIT 内网映射。
func IsBlockedNonPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	ip := addr.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip.Is4() {
		b := ip.As4()
		// 0.0.0.0/8, 100.64.0.0/10 (CGNAT + 阿里云 IMDS 100.100.100.200), 192.0.0.0/24, 198.18.0.0/15, 240.0.0.0/4
		if b[0] == 0 ||
			(b[0] == 100 && (b[1]&0xc0) == 64) ||
			(b[0] == 192 && b[1] == 0 && b[2] == 0) ||
			(b[0] == 198 && (b[1] == 18 || b[1] == 19)) ||
			b[0] >= 240 {
			return true
		}
		return false
	}
	// IPv6: Teredo/6to4/NAT64(64:ff9b::/96)/SIIT(::ffff:0:0:0/96)/discard(100::/64)/doc(2001:db8::/32)
	b16 := ip.As16()
	// NAT64 64:ff9b::/96 or 64:ff9b:1::/48
	if b16[0] == 0x00 && b16[1] == 0x64 && b16[2] == 0xff && b16[3] == 0x9b {
		embedded, ok := netip.AddrFromSlice(b16[12:16])
		if !ok || IsBlockedNonPublicAddr(embedded) {
			return true
		}
	}
	// SIIT ::ffff:0:0/96 (bytes 8..9 == 0xff, 10..11 == 0) 以及误多写一组 0 的变体 (bytes 6..7 == 0xff, 8..11 == 0)
	if (b16[0] == 0 && b16[1] == 0 && b16[2] == 0 && b16[3] == 0 &&
		b16[4] == 0 && b16[5] == 0 && b16[6] == 0 && b16[7] == 0 &&
		b16[8] == 0xff && b16[9] == 0xff && b16[10] == 0 && b16[11] == 0) ||
		(b16[0] == 0 && b16[1] == 0 && b16[2] == 0 && b16[3] == 0 &&
			b16[4] == 0 && b16[5] == 0 && b16[6] == 0xff && b16[7] == 0xff &&
			b16[8] == 0 && b16[9] == 0 && b16[10] == 0 && b16[11] == 0) {
		embedded, ok := netip.AddrFromSlice(b16[12:16])
		if !ok || IsBlockedNonPublicAddr(embedded) {
			return true
		}
	}
	// 6to4 2002::/16
	if b16[0] == 0x20 && b16[1] == 0x02 {
		embedded, ok := netip.AddrFromSlice(b16[2:6])
		if !ok || IsBlockedNonPublicAddr(embedded) {
			return true
		}
	}
	return false
}

// ValidatePublicHTTPURL 校验外部图片或扩展源 URL 是否为合法的公网 HTTP(S) 地址（同步拦截八进制/十进制畸形 IPv4）。
func ValidatePublicHTTPURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("地址不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return nil, errors.New("地址格式无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("仅允许 http 或 https 协议")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("禁止访问本地或内网主机")
	}
	// 拦截十进制/十六进制/八进制非标准 IPv4（如 0x7f000001 或 2130706433）
	if isNumericOrHexIPv4Obfuscation(host) {
		return nil, errors.New("禁止非标准数字 IP 地址")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if IsBlockedNonPublicAddr(ip) {
			return nil, errors.New("禁止访问非公网 IP 地址")
		}
	}
	return u, nil
}

func isNumericOrHexIPv4Obfuscation(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		// netip.ParseAddr 仅接受严格规范十进制点分 IPv4 或 IPv6
		return false
	}
	parts := strings.Split(host, ".")
	allNumOrHex := true
	for _, p := range parts {
		if p == "" {
			allNumOrHex = false
			break
		}
		if strings.HasPrefix(p, "0x") {
			for _, ch := range p[2:] {
				if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
					allNumOrHex = false
					break
				}
			}
			continue
		}
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				allNumOrHex = false
				break
			}
		}
	}
	return allNumOrHex && len(parts) >= 1 && len(parts) <= 4
}

func publicOnlyDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || IsBlockedNonPublicAddr(ip) {
		return fmt.Errorf("安全策略已拦截非公网目标地址 %s", host)
	}
	return nil
}

// Router 统一管理国内外双路 HTTP 客户端与动态代理热切换。
type Router struct {
	configuredProxy atomic.Value // string
	directClient    *http.Client
	publicDirect    *http.Client
	splitClient     *http.Client
	mu              sync.Mutex
	parsedCacheRaw  string
	parsedCacheURL  *url.URL
}

func NewRouter(initialProxy string) *Router {
	norm, _ := NormalizeProxyURL(initialProxy)
	r := &Router{}
	r.configuredProxy.Store(norm)

	baseDialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	publicDialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   publicOnlyDialControl,
	}

	// 1. 国内强制直连客户端（显式 Proxy: nil，绝对绕过环境变量与系统代理）
	directTransport := &http.Transport{
		Proxy:                 nil,
		DialContext:           baseDialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	r.directClient = &http.Client{
		Transport: directTransport,
		Timeout:   15 * time.Second,
	}

	// 2. 公网防 SSRF 直连客户端（用于图片代理拉取国内图床，同时封堵 DNS 重绑定到内网）
	publicDirectTransport := directTransport.Clone()
	publicDirectTransport.Proxy = nil
	publicDirectTransport.DialContext = publicDialer.DialContext
	r.publicDirect = &http.Client{
		Transport: publicDirectTransport,
		Timeout:   15 * time.Second,
	}

	// 3. 智能分流客户端（国内目标 Proxy: nil 直连，海外目标动态走配置代理/系统代理）
	splitTransport := directTransport.Clone()
	splitTransport.Proxy = r.ProxyForRequest
	r.splitClient = &http.Client{
		Transport: splitTransport,
		Timeout:   20 * time.Second,
	}
	return r
}

// SetConfiguredProxy 热更新用户配置的代理地址（留空表示自动跟随系统代理）。
func (r *Router) SetConfiguredProxy(raw string) error {
	norm, err := NormalizeProxyURL(raw)
	if err != nil {
		return err
	}
	r.configuredProxy.Store(norm)
	InvalidateAutoProxyCache()
	return nil
}

func (r *Router) ConfiguredProxy() string {
	if v := r.configuredProxy.Load(); v != nil {
		return v.(string)
	}
	return ""
}

// EffectiveProxy 返回当前海外请求实际生效的代理地址及来源说明。
func (r *Router) EffectiveProxy() (proxyURL string, source string) {
	if cfg := r.ConfiguredProxy(); cfg != "" {
		return cfg, "手动配置"
	}
	return DetectAutoProxy()
}

// ProxyForRequest 可直接挂载到 http.Transport.Proxy 及内置 PanSou 引擎：
// 国内域名/接口强制返回 (nil, nil) 直连；海外域名动态返回生效代理。
func (r *Router) ProxyForRequest(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if IsDomesticHost(req.URL.Host) {
		return nil, nil
	}
	eff, _ := r.EffectiveProxy()
	if eff == "" {
		return nil, nil
	}
	r.mu.Lock()
	if eff == r.parsedCacheRaw && r.parsedCacheURL != nil {
		u := r.parsedCacheURL
		r.mu.Unlock()
		return u, nil
	}
	parsed, err := url.Parse(eff)
	if err == nil {
		r.parsedCacheRaw = eff
		r.parsedCacheURL = parsed
	}
	r.mu.Unlock()
	if err != nil {
		return nil, nil
	}
	return parsed, nil
}

func (r *Router) DirectClient() *http.Client       { return r.directClient }
func (r *Router) PublicDirectClient() *http.Client { return r.publicDirect }
func (r *Router) SplitClient() *http.Client        { return r.splitClient }

// RouteProbeResult 双路网络测速结果（供设置页一键诊断与草稿代理即时测活）。
type RouteProbeResult struct {
	Name       string `json:"name"`
	Target     string `json:"target"`
	RouteMode  string `json:"route_mode"`
	ProxyUsed  string `json:"proxy_used,omitempty"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"`
	LatencyMS  int64  `json:"latency_ms"`
	Message    string `json:"message"`
}

type DiagnosticsReport struct {
	ConfiguredProxy string             `json:"configured_proxy"`
	EffectiveProxy  string             `json:"effective_proxy"`
	ProxySource     string             `json:"proxy_source"`
	DirectProbe     RouteProbeResult   `json:"direct_probe"`
	OverseasProbe   RouteProbeResult   `json:"overseas_probe"`
	ExtraProbes     []RouteProbeResult `json:"extra_probes,omitempty"`
}

// Diagnose 并发探测国内直连（豆瓣）与海外代理（Telegram），支持传入未保存的草稿代理地址即时测试。
func (r *Router) Diagnose(ctx context.Context, draftProxyOverride *string) (DiagnosticsReport, error) {
	effProxy, src := r.EffectiveProxy()
	overseasClient := r.splitClient
	var tempTransport *http.Transport

	if draftProxyOverride != nil {
		trimmed := strings.TrimSpace(*draftProxyOverride)
		if trimmed != "" {
			norm, err := NormalizeProxyURL(trimmed)
			if err != nil {
				return DiagnosticsReport{}, err
			}
			parsed, _ := url.Parse(norm)
			effProxy = norm
			src = "未保存草稿测试"
			tempTransport = &http.Transport{
				Proxy:               http.ProxyURL(parsed),
				ForceAttemptHTTP2:   true,
				TLSHandshakeTimeout: 6 * time.Second,
			}
			overseasClient = &http.Client{Transport: tempTransport, Timeout: 8 * time.Second}
		} else {
			effProxy, src = DetectAutoProxy()
			if effProxy != "" {
				parsed, _ := url.Parse(effProxy)
				tempTransport = &http.Transport{
					Proxy:               http.ProxyURL(parsed),
					ForceAttemptHTTP2:   true,
					TLSHandshakeTimeout: 6 * time.Second,
				}
				overseasClient = &http.Client{Transport: tempTransport, Timeout: 8 * time.Second}
			} else {
				overseasClient = r.publicDirect
			}
		}
	}
	if tempTransport != nil {
		defer tempTransport.CloseIdleConnections()
	}

	var wg sync.WaitGroup
	var directRes, overseasRes RouteProbeResult
	wg.Add(2)

	go func() {
		defer wg.Done()
		directRes = probeEndpoint(ctx, r.directClient, "国内影视直连（豆瓣）",
			"https://m.douban.com/rexxar/api/v2/subject_collection/movie_showing/items?start=0&count=1",
			map[string]string{
				"Referer":    "https://m.douban.com/movie/",
				"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148",
			},
			"强制直连 (Proxy: nil)", "")
	}()

	go func() {
		defer wg.Done()
		mode := "海外代理转发"
		if effProxy == "" {
			mode = "直连回退（未检出本地代理）"
		}
		overseasRes = probeEndpoint(ctx, overseasClient, "海外频道检索（Telegram）",
			"https://t.me/s/tgsearchers7",
			map[string]string{
				"User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36",
			},
			mode, RedactProxyURL(effProxy))
	}()

	wg.Wait()

	return DiagnosticsReport{
		ConfiguredProxy: RedactProxyURL(r.ConfiguredProxy()),
		EffectiveProxy:  RedactProxyURL(effProxy),
		ProxySource:     src,
		DirectProbe:     directRes,
		OverseasProbe:   overseasRes,
	}, nil
}

func probeEndpoint(ctx context.Context, client *http.Client, name, target string, headers map[string]string, mode, proxyUsed string) RouteProbeResult {
	pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	start := time.Now()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, target, nil)
	if err != nil {
		return RouteProbeResult{Name: name, Target: target, RouteMode: mode, ProxyUsed: proxyUsed, Message: "构造请求失败"}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return RouteProbeResult{
			Name:      name,
			Target:    target,
			RouteMode: mode,
			ProxyUsed: proxyUsed,
			LatencyMS: elapsed,
			Message:   humanizeNetError(err),
		}
	}
	defer resp.Body.Close()
	ok := resp.StatusCode >= 200 && resp.StatusCode < 400
	msg := fmt.Sprintf("连通正常 (HTTP %d)", resp.StatusCode)
	if !ok {
		msg = fmt.Sprintf("上游返回异常状态 (HTTP %d)", resp.StatusCode)
	}
	return RouteProbeResult{
		Name:       name,
		Target:     target,
		RouteMode:  mode,
		ProxyUsed:  proxyUsed,
		OK:         ok,
		StatusCode: resp.StatusCode,
		LatencyMS:  elapsed,
		Message:    msg,
	}
}

func humanizeNetError(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "context deadline exceeded") || strings.Contains(s, "Client.Timeout"):
		return "连接超时，请检查网络或本地代理端口是否开启"
	case strings.Contains(s, "connection refused"):
		return "代理端口拒绝连接，请确认本地代理软件已启动且端口一致"
	case strings.Contains(s, "no such host"):
		return "域名解析失败，请检查当前网络连接"
	default:
		return "网络请求失败：" + s
	}
}
