package imgproxy

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1518830942/reelpan/internal/netrouter"
)

const (
	maxImageBytes    = 10 << 20 // 单图最大 10 MiB
	defaultL1MaxByte = 32 << 20 // L1 内存 LRU 上限 32 MiB
	diskCacheTTL     = 14 * 24 * time.Hour
	fetchTimeout     = 15 * time.Second
	browserUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"
)

var (
	errImageTooLarge   = errors.New("上游图片体积超出 10 MiB 限制")
	errUnsafeMediaType = errors.New("上游返回内容不是安全的光栅图片")
)

// allowedHostSuffixes 允许代理的影视海报与频道封面图床域名白名单。
var allowedHostSuffixes = []string{
	"doubanio.com",
	"pipi.cn",
	"meituan.net",
	"meituan.com",
	"maoyan.com",
	"bgm.tv",
	"bangumi.tv",
	"chii.in",
	"telesco.pe",
	"telegram.org",
	"sinaimg.cn",
	"alicdn.com",
	"hdslb.com",
}

// doubanFallbackMirrors 豆瓣官方稳定同源海报镜像，用于自动拯救 img9 等偶发 502 或返回校验页的节点。
var doubanFallbackMirrors = []string{
	"img1.doubanio.com",
	"img2.doubanio.com",
	"img3.doubanio.com",
}

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type cachedImage struct {
	data []byte
	mime string
	etag string
}

type lruNode struct {
	key string
	img *cachedImage
}

type byteLRU struct {
	mu       sync.Mutex
	maxBytes int64
	curBytes int64
	ll       *list.List
	items    map[string]*list.Element
}

func newByteLRU(maxBytes int64) *byteLRU {
	if maxBytes <= 0 {
		maxBytes = defaultL1MaxByte
	}
	return &byteLRU{
		maxBytes: maxBytes,
		ll:       list.New(),
		items:    make(map[string]*list.Element, 256),
	}
}

func (c *byteLRU) get(key string) (*cachedImage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ele, ok := c.items[key]; ok {
		c.ll.MoveToFront(ele)
		return ele.Value.(*lruNode).img, true
	}
	return nil, false
}

func (c *byteLRU) put(key string, img *cachedImage) {
	if img == nil {
		return
	}
	sz := int64(len(img.data))
	if sz <= 0 || sz > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if ele, ok := c.items[key]; ok {
		old := ele.Value.(*lruNode)
		c.curBytes -= int64(len(old.img.data))
		old.img = img
		c.curBytes += sz
		c.ll.MoveToFront(ele)
	} else {
		ele := c.ll.PushFront(&lruNode{key: key, img: img})
		c.items[key] = ele
		c.curBytes += sz
	}

	for c.curBytes > c.maxBytes && c.ll.Len() > 0 {
		tail := c.ll.Back()
		if tail == nil {
			break
		}
		c.ll.Remove(tail)
		node := tail.Value.(*lruNode)
		delete(c.items, node.key)
		c.curBytes -= int64(len(node.img.data))
	}
}

type flightCall struct {
	wg  sync.WaitGroup
	val *cachedImage
	err error
}

type flightGroup struct {
	mu sync.Mutex
	m  map[string]*flightCall
}

// do 合并同一图片 URL 的并发回源请求，内置 defer + recover() 防止意外 panic 造成等待协程永久死锁。
func (g *flightGroup) do(key string, fn func() (*cachedImage, error)) (res *cachedImage, retErr error) {
	g.mu.Lock()
	if g.m == nil {
		g.m = make(map[string]*flightCall)
	}
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err
	}
	c := &flightCall{}
	c.wg.Add(1)
	g.m[key] = c
	g.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			c.err = fmt.Errorf("图片回源内部异常: %v", r)
			c.val = nil
			res = nil
			retErr = c.err
		}
		g.mu.Lock()
		delete(g.m, key)
		g.mu.Unlock()
		c.wg.Done()
	}()

	c.val, c.err = fn()
	return c.val, c.err
}

// Proxy 提供防盗链、豆瓣多镜像自动回退、防 SSRF 与双层缓存的图片代理服务。
type Proxy struct {
	cacheDir   string
	router     *netrouter.Router
	directDoer httpDoer
	splitDoer  httpDoer
	l1         *byteLRU
	flights    flightGroup
}

func New(dataDir string, router *netrouter.Router) (*Proxy, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("图片缓存目录不能为空")
	}
	if router == nil {
		router = netrouter.NewRouter("")
	}
	cacheDir := filepath.Join(dataDir, "imgcache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, fmt.Errorf("初始化图片缓存目录失败: %w", err)
	}

	return &Proxy{
		cacheDir:   cacheDir,
		router:     router,
		directDoer: wrapSafeRedirectClient(router.PublicDirectClient()),
		splitDoer:  wrapSafeRedirectClient(router.SplitClient()),
		l1:         newByteLRU(defaultL1MaxByte),
	}, nil
}

func wrapSafeRedirectClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{Timeout: fetchTimeout}
	}
	cp := *base
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return errors.New("重定向次数过多")
		}
		u, err := netrouter.ValidatePublicHTTPURL(req.URL.String())
		if err != nil {
			return fmt.Errorf("拦截不安全的重定向目标: %w", err)
		}
		if !isAllowedImageHost(u.Host) {
			return errors.New("重定向目标不在允许的图床白名单内")
		}
		return nil
	}
	return &cp
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writePlainError(w, http.StatusMethodNotAllowed, "仅支持 GET 或 HEAD 请求")
		return
	}

	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writePlainError(w, http.StatusBadRequest, "缺少图片 url 参数")
		return
	}

	u, err := netrouter.ValidatePublicHTTPURL(rawURL)
	if err != nil || !isAllowedImageHost(u.Host) {
		writePlainError(w, http.StatusForbidden, "目标图片地址不在允许的公网图床范围内")
		return
	}

	canonicalURL := u.String()
	cacheKey := hashCacheKey(canonicalURL)

	if img, ok := p.l1.get(cacheKey); ok {
		serveCachedImage(w, r, img)
		return
	}

	if img, ok := p.readDisk(cacheKey); ok {
		p.l1.put(cacheKey, img)
		serveCachedImage(w, r, img)
		return
	}

	reqCtx := r.Context()
	img, err := p.flights.do(cacheKey, func() (*cachedImage, error) {
		if hit, ok := p.l1.get(cacheKey); ok {
			return hit, nil
		}
		if hit, ok := p.readDisk(cacheKey); ok {
			p.l1.put(cacheKey, hit)
			return hit, nil
		}
		// 使用独立超时上下文执行回源，避免首个请求中途取消拖垮合并等待的同图请求
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), fetchTimeout)
		defer cancel()

		fetched, err := p.fetchWithFallback(fetchCtx, u)
		if err != nil {
			return nil, err
		}
		p.l1.put(cacheKey, fetched)
		_ = p.writeDisk(cacheKey, fetched.data)
		return fetched, nil
	})
	if err != nil || img == nil {
		if errors.Is(err, errImageTooLarge) {
			writePlainError(w, http.StatusBadGateway, "上游图片体积超过限制")
			return
		}
		writePlainError(w, http.StatusBadGateway, "拉取上游图片失败")
		return
	}

	serveCachedImage(w, r, img)
}

func serveCachedImage(w http.ResponseWriter, r *http.Request, img *cachedImage) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "public, max-age=604800, immutable")
	h.Set("ETag", img.etag)

	if etagMatches(r.Header.Get("If-None-Match"), img.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	h.Set("Content-Type", img.mime)
	h.Set("Content-Length", strconv.Itoa(len(img.data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(img.data)
	}
}

func writePlainError(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, msg)
}

func (p *Proxy) fetchWithFallback(ctx context.Context, target *url.URL) (*cachedImage, error) {
	candidates := buildCandidateURLs(target)
	var lastErr error
	for _, cand := range candidates {
		img, err := p.fetchSingle(ctx, cand)
		if err == nil && img != nil {
			return img, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("未获取到有效图片")
	}
	return nil, lastErr
}

func (p *Proxy) fetchSingle(ctx context.Context, target *url.URL) (*cachedImage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	if ref := refererForHost(target.Host); ref != "" {
		req.Header.Set("Referer", ref)
	}

	doer := p.splitDoer
	if netrouter.IsDomesticHost(target.Host) {
		doer = p.directDoer
	}

	resp, err := doer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("上游状态码 %d", resp.StatusCode)
	}
	if resp.ContentLength > maxImageBytes {
		return nil, errImageTooLarge
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, errImageTooLarge
	}

	mime, ok := detectSafeRasterMIME(data)
	if !ok {
		return nil, errUnsafeMediaType
	}

	return &cachedImage{
		data: data,
		mime: mime,
		etag: computeStrongETag(data),
	}, nil
}

// buildCandidateURLs 为豆瓣 img*.doubanio.com 自动生成 img1/img2/img3 官方同源镜像回退序列。
func buildCandidateURLs(u *url.URL) []*url.URL {
	out := make([]*url.URL, 0, 4)
	first := *u
	out = append(out, &first)

	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if isDoubanImageMirrorHost(host) {
		for _, mirror := range doubanFallbackMirrors {
			if mirror == host {
				continue
			}
			cp := *u
			if port != "" {
				cp.Host = net.JoinHostPort(mirror, port)
			} else {
				cp.Host = mirror
			}
			out = append(out, &cp)
		}
	}
	return out
}

func isDoubanImageMirrorHost(host string) bool {
	if !strings.HasPrefix(host, "img") || !strings.HasSuffix(host, ".doubanio.com") {
		return false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(host, "img"), ".doubanio.com")
	if mid == "" {
		return false
	}
	for _, ch := range mid {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func isAllowedImageHost(rawHost string) bool {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return false
	}
	for _, domain := range allowedHostSuffixes {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func refererForHost(rawHost string) string {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	switch {
	case host == "doubanio.com" || strings.HasSuffix(host, ".doubanio.com"):
		return "https://movie.douban.com/"
	case host == "pipi.cn" || strings.HasSuffix(host, ".pipi.cn"),
		host == "meituan.net" || strings.HasSuffix(host, ".meituan.net"),
		host == "meituan.com" || strings.HasSuffix(host, ".meituan.com"),
		host == "maoyan.com" || strings.HasSuffix(host, ".maoyan.com"):
		return "https://m.maoyan.com/"
	case host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com"):
		return "https://www.bilibili.com/"
	case host == "sinaimg.cn" || strings.HasSuffix(host, ".sinaimg.cn"):
		return "https://weibo.com/"
	case host == "bgm.tv" || strings.HasSuffix(host, ".bgm.tv"),
		host == "bangumi.tv" || strings.HasSuffix(host, ".bangumi.tv"),
		host == "chii.in" || strings.HasSuffix(host, ".chii.in"):
		return "https://bgm.tv/"
	default:
		return ""
	}
}

// detectSafeRasterMIME 严格通过真实字节魔数识别 JPEG / PNG / GIF / WebP / AVIF 五种安全光栅图像，
// 彻底阻断 SVG / HTML / XML / 脚本等可触发同源 XSS 的载荷，并防止短 ftyp 盒子切片越界。
func detectSafeRasterMIME(b []byte) (string, bool) {
	// 1. JPEG: FF D8 FF
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return "image/jpeg", true
	}
	// 2. PNG: 89 50 4E 47 0D 0A 1A 0A
	if len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "image/png", true
	}
	// 3. GIF: GIF87a / GIF89a
	if len(b) >= 6 && (bytes.Equal(b[:6], []byte("GIF87a")) || bytes.Equal(b[:6], []byte("GIF89a"))) {
		return "image/gif", true
	}
	// 4. WebP: RIFF....WEBP
	if len(b) >= 12 && bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	// 5. AVIF: ISO BMFF ftyp box (len >= 12 且 b[4:8] == "ftyp")
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		major := string(b[8:12])
		if major == "avif" || major == "avis" {
			return "image/avif", true
		}
		boxSize := uint64(binary.BigEndian.Uint32(b[0:4]))
		limit := len(b)
		if limit > 64 {
			limit = 64
		}
		if boxSize >= 16 && int(boxSize) < limit {
			limit = int(boxSize)
		}
		if boxSize >= 20 && limit >= 20 {
			for off := 16; off+4 <= limit; off += 4 {
				brand := string(b[off : off+4])
				if brand == "avif" || brand == "avis" {
					return "image/avif", true
				}
			}
		}
	}
	return "", false
}

func computeStrongETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func etagMatches(inmHeader, currentETag string) bool {
	inm := strings.TrimSpace(inmHeader)
	if inm == "" || currentETag == "" {
		return false
	}
	if inm == "*" {
		return true
	}
	for _, part := range strings.Split(inm, ",") {
		cand := strings.TrimSpace(part)
		cand = strings.TrimPrefix(cand, "W/")
		if cand == currentETag {
			return true
		}
	}
	return false
}

func hashCacheKey(canonicalURL string) string {
	sum := sha256.Sum256([]byte(canonicalURL))
	return hex.EncodeToString(sum[:])
}

func (p *Proxy) diskFilePath(key string) string {
	sub := "00"
	if len(key) >= 2 {
		sub = key[:2]
	}
	return filepath.Join(p.cacheDir, sub, key+".img")
}

func (p *Proxy) readDisk(key string) (*cachedImage, bool) {
	fp := p.diskFilePath(key)
	info, err := os.Stat(fp)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxImageBytes {
		return nil, false
	}
	if time.Since(info.ModTime()) > diskCacheTTL {
		return nil, false
	}
	f, err := os.Open(fp)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes {
		return nil, false
	}
	mime, ok := detectSafeRasterMIME(data)
	if !ok {
		_ = os.Remove(fp)
		return nil, false
	}
	return &cachedImage{
		data: data,
		mime: mime,
		etag: computeStrongETag(data),
	}, true
}

func (p *Proxy) writeDisk(key string, data []byte) error {
	if len(data) == 0 || len(data) > maxImageBytes {
		return nil
	}
	fp := p.diskFilePath(key)
	dir := filepath.Dir(fp)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".imgtmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, fp); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
