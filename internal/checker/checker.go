package checker

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	psmodel "pansou/model"
	psservice "pansou/service"

	"github.com/1518830942/reelpan/internal/config"
	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

const maxCheckBodyBytes = 2 << 20 // 2 MiB

type CheckOutcome struct {
	ResourceID string `json:"resource_id"`
	Status     string `json:"status"` // "ok" | "bad" | "locked" | "uncertain" | "unsupported"
	Summary    string `json:"summary"`
	CheckedAt  int64  `json:"checked_at"`
	CacheHit   bool   `json:"cache_hit"`
}

type Checker struct {
	dataDir  string
	store    *store.Store
	router   *netrouter.Router
	client   *http.Client
	checkSvc *psservice.CheckService
}

var supportedCheckDrives = map[string]bool{
	"baidu":  true,
	"quark":  true,
	"aliyun": true,
	"123":    true,
	"xunlei": true,
	"tianyi": true,
	"uc":     true,
	"115":    true,
	"mobile": true,
}

func New(dataDir string, st *store.Store, router *netrouter.Router) *Checker {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = config.ResolveDefaultDataDir()
	}
	var directClient *http.Client
	if router != nil {
		// 所有国内网盘接口强制走 DirectClient (Proxy: nil)，绝不经过代理绕远
		directClient = router.DirectClient()
	} else {
		directClient = newFallbackDirectClient()
	}
	return newWithClient(dataDir, st, router, directClient)
}

func newWithClient(dataDir string, st *store.Store, router *netrouter.Router, directClient *http.Client) *Checker {
	if directClient == nil {
		directClient = newFallbackDirectClient()
	}
	cacheFile := filepath.Join(dataDir, "pansou-cache", "check_cache.db")
	svc := psservice.NewCheckServiceWithConfig(cacheFile, directClient)
	return &Checker{
		dataDir:  dataDir,
		store:    st,
		router:   router,
		client:   directClient,
		checkSvc: svc,
	}
}

func newFallbackDirectClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dialer.DialContext,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 8 * time.Second,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		},
	}
}

func (c *Checker) Close() error {
	if c == nil || c.checkSvc == nil {
		return nil
	}
	return c.checkSvc.Close()
}

// CheckResources 并发执行 9 大网盘免登录实时验活，并将状态及用户补填的有效提取码同步写回 SQLite。
func (c *Checker) CheckResources(ctx context.Context, ids []string, overridePasscode string) ([]CheckOutcome, error) {
	if c.store == nil {
		return nil, errors.New("store 未初始化")
	}

	cleanIDs := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return []CheckOutcome{}, nil
	}

	override := strings.TrimSpace(overridePasscode)

	type indexedOutcome struct {
		idx     int
		outcome CheckOutcome
		valid   bool
	}

	results := make([]indexedOutcome, len(cleanIDs))
	conc := 6
	if len(cleanIDs) < conc {
		conc = len(cleanIDs)
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup

	for i, id := range cleanIDs {
		i, id := i, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			out, ok := c.checkSingleResource(ctx, id, override)
			results[i] = indexedOutcome{idx: i, outcome: out, valid: ok}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil && len(cleanIDs) > 0 {
		// 若上下文已取消但已有部分结果，仍返回已完成部分
		partial := make([]CheckOutcome, 0, len(cleanIDs))
		for _, r := range results {
			if r.valid {
				partial = append(partial, r.outcome)
			}
		}
		if len(partial) == 0 {
			return nil, err
		}
		return partial, nil
	}

	out := make([]CheckOutcome, 0, len(cleanIDs))
	for _, r := range results {
		if r.valid {
			out = append(out, r.outcome)
		}
	}
	return out, nil
}

func (c *Checker) checkSingleResource(ctx context.Context, id string, overridePasscode string) (CheckOutcome, bool) {
	res, err := c.store.GetResource(id)
	if err != nil || res == nil {
		return CheckOutcome{}, false
	}

	drive := strings.ToLower(strings.TrimSpace(res.DriveType))
	nowSec := time.Now().Unix()

	if !supportedCheckDrives[drive] {
		summary := fmt.Sprintf("%s暂不支持在线免登验活", store.DriveLabel(drive))
		_ = c.store.UpdateResourceCheck(res.ID, "unsupported", summary, "", nowSec)
		return CheckOutcome{
			ResourceID: res.ID,
			Status:     "unsupported",
			Summary:    summary,
			CheckedAt:  nowSec,
			CacheHit:   false,
		}, true
	}

	effectivePass := strings.TrimSpace(res.Passcode)
	hasOverride := overridePasscode != ""
	if hasOverride {
		effectivePass = overridePasscode
	}

	var status, summary string
	var cacheHit bool
	var checkedAt int64

	// 123云盘带提取码（尤其是此前为 locked 后用户补填提取码）时，直接调用分享列表接口精确验证提取码真伪
	if drive == "123" && effectivePass != "" && (hasOverride || res.CheckStatus == "locked") {
		st, sum, err123 := c.verify123WithPasscode(ctx, res.ShareURL, effectivePass)
		if err123 == nil {
			status = st
			summary = sum
			checkedAt = time.Now().Unix()
			cacheHit = false
		}
	}

	if status == "" {
		checkURL := prepareCheckURL(drive, res.ShareURL, effectivePass, hasOverride && (res.CheckStatus == "locked" || overridePasscode != res.Passcode))
		resp := c.checkSvc.Check([]psmodel.CheckItem{
			{
				DiskType: drive,
				URL:      checkURL,
				Password: effectivePass,
			},
		})
		if len(resp.Results) == 0 {
			status = "uncertain"
			summary = "未能获取检测响应"
			checkedAt = nowSec
		} else {
			r0 := resp.Results[0]
			status = normalizeCheckState(r0.State)
			summary = strings.TrimSpace(r0.Summary)
			if summary == "" {
				summary = defaultSummaryForStatus(status)
			}
			cacheHit = r0.CacheHit
			checkedAt = normalizeUnixSec(r0.CheckedAt, nowSec)
		}
	}

	// 决定是否把用户补填的新提取码持久化入库
	passToPersist := ""
	if hasOverride {
		if status == "ok" || res.Passcode == "" {
			passToPersist = overridePasscode
		}
	}
	_ = c.store.UpdateResourceCheck(res.ID, status, summary, passToPersist, checkedAt)

	return CheckOutcome{
		ResourceID: res.ID,
		Status:     status,
		Summary:    summary,
		CheckedAt:  checkedAt,
		CacheHit:   cacheHit,
	}, true
}

func prepareCheckURL(drive, rawURL, passcode string, bustLockedCache bool) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	q := u.Query()
	if passcode != "" {
		switch drive {
		case "baidu", "quark", "uc", "xunlei":
			q.Set("pwd", passcode)
		case "115":
			q.Set("password", passcode)
		}
	}
	// 当用户补填新提取码重验此前 locked 的天翼/移动/阿里链接时，附加查询参数以绕过旧的无密码 locked 缓存槽
	if bustLockedCache && passcode != "" {
		switch drive {
		case "tianyi", "mobile", "aliyun", "123":
			q.Set("_rp_pwd", passcode)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Checker) verify123WithPasscode(ctx context.Context, shareURL, passcode string) (status string, summary string, err error) {
	shareKey := parse123ShareKey(shareURL)
	if shareKey == "" {
		return "uncertain", "无法解析 123云盘分享码", nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	apiURL := fmt.Sprintf(
		"https://www.123pan.com/b/api/share/get?limit=20&next=1&orderBy=file_name&orderDirection=asc&shareKey=%s&SharePwd=%s&ParentFileId=0&Page=1",
		url.QueryEscape(shareKey),
		url.QueryEscape(passcode),
	)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Platform", "web")
	req.Header.Set("Origin", "https://www.123pan.com")
	req.Header.Set("Referer", "https://www.123pan.com/s/"+shareKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckBodyBytes))
	if err != nil {
		return "", "", err
	}

	var parsed struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			InfoList []json.RawMessage `json:"InfoList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "uncertain", "响应解析失败", nil
	}

	if parsed.Code == 0 {
		return "ok", "链接及提取码有效", nil
	}
	msgLower := strings.ToLower(parsed.Message)
	switch {
	case containsAnySub(msgLower, "提取码", "分享码错误", "密码", "pwd"):
		return "locked", firstText(parsed.Message, "提取码错误或需要提取码"), nil
	case containsAnySub(msgLower, "失效", "不存在", "过期", "取消", "违规", "删除"):
		return "bad", firstText(parsed.Message, "分享链接已失效"), nil
	default:
		return "bad", firstText(parsed.Message, "分享链接不可用"), nil
	}
}

func normalizeCheckState(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ok":
		return "ok"
	case "bad":
		return "bad"
	case "locked":
		return "locked"
	case "unsupported":
		return "unsupported"
	default:
		return "uncertain"
	}
}

func defaultSummaryForStatus(status string) string {
	switch status {
	case "ok":
		return "链接有效"
	case "bad":
		return "链接已失效"
	case "locked":
		return "需要提取码"
	case "unsupported":
		return "暂不支持在线检测"
	default:
		return "暂时无法确认链接状态"
	}
}

func normalizeUnixSec(ts int64, fallbackSec int64) int64 {
	if ts <= 0 {
		return fallbackSec
	}
	if ts > 1_000_000_000_000 {
		return ts / 1000
	}
	return ts
}
