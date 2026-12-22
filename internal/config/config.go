package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const AppVersion = "1.1.0"

// FastWaveChannels 第一梯队高产多网盘 Telegram 频道（用于 1~2 秒首屏 SSE 秒出结果，覆盖百度/夸克/阿里/123/天翼/迅雷/UC/115）。
var FastWaveChannels = []string{
	"tgsearchers7", "bdwpzhpd", "Baidu_netdisk", "baidyunpan", "tgbokee", "phzvip",
	"Quark_Movies", "yunpanquark", "Q66Share", "Aliyun_4K_Movies", "shareAliyun",
	"yp123pan", "xx123pan", "zyfb123", "tianyifc", "yunpan189",
	"yunpanxunlei", "XunLeiPinDao", "ucquark", "yunpanuc",
	"Lsp115", "Channel_Shares_115", "gotopan", "peccxinpd", "PanjClub", "Netdisk_Movies",
}

// BuiltinPanSouChannels 进程内聚合引擎全量精选公开频道（覆盖主流与老片专精源）。
var BuiltinPanSouChannels = []string{
	"tgsearchers7", "Aliyun_4K_Movies", "yunpanx", "yp123pan", "yunpanxunlei", "tianyifc",
	"peccxinpd", "gotopan", "PanjClub", "baicaoZY", "MCPH02", "MCPH03", "bdwpzhpd",
	"Q66Share", "ucwpzy", "shareAliyun", "Quark_Movies", "XiangxiuNBB", "ucquark",
	"xx123pan", "yingshifenxiang123", "zyfb123", "Lsp115", "taoxgzy", "Channel_Shares_115",
	"vip115hot", "wp123zy", "yunpan139", "yunpan189", "yunpanuc", "yydf_hzl", "leoziyuan",
	"TG654TG", "QukanMovie", "movielover8888_film3", "Baidu_netdisk", "KaiPanshare",
	"PikPak_Share_Channel", "QuarkFree", "yunpanNB", "pxyunpanxunlei", "jxwpzy",
	"kuakedongman", "guoman4K", "SharePanFilms", "dzsgx", "douerpan", "Netdisk_Movies",
	"yunpanquark", "jzmm_123pan", "wpan8", "regeng115", "regeng123", "yy80986098",
	"pan_guangya", "quark_res", "dianying4k", "tgbokee", "ucshare", "gokuapan", "WFYSFX03",
	"gimy100", "gimy115iso", "phzvip", "zhoulanziyuan", "wpzyk", "XunLeiPinDao",
	"a123fxme", "WPpindao", "kuyupan", "gdsharing", "alyp_17362", "baidyunpan", "yunpans",
	"rbzhwpzy", "Panzi88com",
}

// CuratedPanSouPlugins 默认启用的影视网盘资源站插件（已物理剔除成人与纯 BT 种子追踪器）。
var CuratedPanSouPlugins = []string{
	"dyyjpro", "duoduo", "djgou", "feikuai", "gaoqing888", "hdmoli", "haitunsou",
	"hunhepan", "ikantv", "jutoushe", "kkv", "dy4k", "libvio", "lingjisp", "lou1",
	"melost", "meitizy", "miosou", "ouge", "panlian", "pansearch", "qqpd", "quark4k",
	"quarksoo", "quarktv", "sousou", "wanou", "weibo", "xb6v", "xiaokupan", "xiaozhang",
	"xiaoyu", "yingso", "yunso", "yunsou", "zlxapp", "zxzj", "rrbt", "quarkres", "huban",
	"labi", "muou", "shandian", "zhizhen", "cyg", "dyyj", "susu", "5266ys", "dygang",
	"leso", "aipan", "sopanya", "hjzhencai", "pan365", "erxiaopan", "488run", "woniu",
	"jikepan", "panta", "qupansou", "pan666", "panyq", "hdr4k", "haisou", "miaoso",
}

type Config struct {
	Host            string
	Port            int
	DataDir         string
	WebDistDir      string // 可选外部前端目录覆盖；留空时直接使用二进制 go:embed 内嵌前端
	InitialProxyURL string
	EnableBuiltinPS bool
}

func Load() Config {
	host := strings.TrimSpace(envFirst("REELPAN_HOST", "HOST"))
	if host == "" {
		host = "0.0.0.0"
	}
	port := 8787
	if rawPort := strings.TrimSpace(envFirst("REELPAN_PORT", "PORT")); rawPort != "" {
		if p, err := strconv.Atoi(rawPort); err == nil && p > 0 && p <= 65535 {
			port = p
		}
	}

	dataDir := strings.TrimSpace(os.Getenv("REELPAN_DATA_DIR"))
	if dataDir == "" {
		dataDir = ResolveDefaultDataDir()
	}

	webDist := strings.TrimSpace(os.Getenv("REELPAN_WEB_DIST"))
	proxyURL := strings.TrimSpace(os.Getenv("REELPAN_PROXY_URL"))

	enablePS := true
	if raw := strings.TrimSpace(os.Getenv("REELPAN_BUILTIN_ENGINE")); raw == "0" || strings.EqualFold(raw, "false") {
		enablePS = false
	}

	return Config{
		Host:            host,
		Port:            port,
		DataDir:         dataDir,
		WebDistDir:      webDist,
		InitialProxyURL: proxyURL,
		EnableBuiltinPS: enablePS,
	}
}

// ResolveDefaultDataDir 根据可执行文件真实路径智能定位 data 目录，
// 彻底杜绝在任意工作目录裸跑二进制时把数据库建到项目外的问题。
func ResolveDefaultDataDir() string {
	exe, err := os.Executable()
	if err == nil {
		if resolved, err2 := filepath.EvalSymlinks(exe); err2 == nil {
			exe = resolved
		}
		exeDir := filepath.Dir(exe)
		parent := filepath.Dir(exeDir)
		base := filepath.Base(exeDir)
		if (base == "bin" || base == "build") && fileExists(filepath.Join(parent, "go.mod")) {
			return filepath.Join(parent, "data")
		}
		if fileExists(filepath.Join(exeDir, "go.mod")) {
			return filepath.Join(exeDir, "data")
		}
		// 若不是临时 go-build 目录且可写，则放在可执行文件同级 data/
		if !strings.Contains(exeDir, "go-build") && dirWritableOrCreatable(filepath.Join(exeDir, "data")) {
			return filepath.Join(exeDir, "data")
		}
	}
	if wd, err := os.Getwd(); err == nil && fileExists(filepath.Join(wd, "go.mod")) {
		return filepath.Join(wd, "data")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".reelpan", "data")
	}
	return filepath.Join(".", "data")
}

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirWritableOrCreatable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}
