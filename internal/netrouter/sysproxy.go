package netrouter

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

type detectedProxyCache struct {
	mu        sync.Mutex
	url       string
	source    string // "env", "system", "local_probe", "none"
	expiresAt time.Time
}

var sysProxyCache detectedProxyCache

// DetectAutoProxy 自动检测当前机器可用代理：
// 1. 环境变量 (HTTPS_PROXY / HTTP_PROXY / ALL_PROXY)
// 2. 操作系统代理设置 (macOS scutil --proxy)
// 3. 本机常驻代理端口快速探测 (127.0.0.1:7897)
func DetectAutoProxy() (proxyURL string, source string) {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			if norm, err := NormalizeProxyURL(val); err == nil && norm != "" {
				return norm, "环境变量 (" + key + ")"
			}
		}
	}

	now := time.Now()
	sysProxyCache.mu.Lock()
	if now.Before(sysProxyCache.expiresAt) {
		u, s := sysProxyCache.url, sysProxyCache.source
		sysProxyCache.mu.Unlock()
		return u, s
	}
	sysProxyCache.mu.Unlock()

	u, s := probeOSAndLocalProxy()

	sysProxyCache.mu.Lock()
	sysProxyCache.url = u
	sysProxyCache.source = s
	sysProxyCache.expiresAt = time.Now().Add(15 * time.Second)
	sysProxyCache.mu.Unlock()
	return u, s
}

func InvalidateAutoProxyCache() {
	sysProxyCache.mu.Lock()
	sysProxyCache.expiresAt = time.Time{}
	sysProxyCache.mu.Unlock()
}

func probeOSAndLocalProxy() (string, string) {
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
		cancel()
		if err == nil {
			if u := parseDarwinScutilProxy(string(out)); u != "" {
				return u, "系统代理 (macOS)"
			}
		}
	}

	// 探测本机常见常驻代理端口（优先 127.0.0.1:7897，即使开启 TUN 模式未设系统代理也可直接命中）
	for _, addr := range []string{"127.0.0.1:7897", "127.0.0.1:7890"} {
		conn, err := net.DialTimeout("tcp", addr, 80*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return "http://" + addr, "本机代理探测 (" + addr + ")"
		}
	}
	return "", "未检测到本地代理（海外源退回直连）"
}

func parseDarwinScutilProxy(output string) string {
	kv := make(map[string]string, 16)
	for _, line := range strings.Split(output, "\n") {
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		kv[k] = v
	}
	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
		if u, err := NormalizeProxyURL("http://" + net.JoinHostPort(kv["HTTPSProxy"], kv["HTTPSPort"])); err == nil {
			return u
		}
	}
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		if u, err := NormalizeProxyURL("http://" + net.JoinHostPort(kv["HTTPProxy"], kv["HTTPPort"])); err == nil {
			return u
		}
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" {
		if u, err := NormalizeProxyURL("socks5://" + net.JoinHostPort(kv["SOCKSProxy"], kv["SOCKSPort"])); err == nil {
			return u
		}
	}
	return ""
}
