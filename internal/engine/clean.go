package engine

import (
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1518830942/reelpan/internal/store"
)

// CleanedLink 表示经过脏尾巴剥离、提取码救援与跨镜像归一化后的单条纯净链接。
type CleanedLink struct {
	CanonicalKey string
	DriveType    string
	ShareID      string
	ShareURL     string
	Passcode     string
}

var (
	reURLStart = regexp.MustCompile(`(?i)(https?://|magnet:\?xt=urn:btih:|ed2k://\|file\|)`)
	reMagnet   = regexp.MustCompile(`(?i)magnet:\?[^\s"'<>]*?xt=urn:btih:([a-f0-9]{40}|[a-z2-7]{32})`)
	reEd2k     = regexp.MustCompile(`(?i)ed2k://\|file\|([^|]+)\|(\d+)\|([a-f0-9]{32})\|/?`)

	reLabeledPasscode = regexp.MustCompile(`(?i)(?:提取码|访问码|密码|口令|密钥|key|pwd|passcode|password)\s*[:：=是为]?\s*([a-zA-Z0-9]{4,8})`)
	reTailBareCode    = regexp.MustCompile(`^[\s:：=（(\[【\-]+([a-zA-Z0-9]{4,8})(?:$|[^a-zA-Z0-9])`)
	reContextCode     = regexp.MustCompile(`(?i)(?:提取码|访问码|密码|口令|密钥|pwd|passcode|password|code)\s*[:：=是为]?\s*([a-zA-Z0-9]{4,8})`)

	reFileSize  = regexp.MustCompile(`(?i)(?:^|[^a-zA-Z0-9_./\-])(\d{1,4}(?:\.\d{1,2})?)\s*(TB|GB|MB|T|G)(?:$|[^a-zA-Z0-9_])`)
	reInlineURL = regexp.MustCompile(`(?i)https?://[^\s"'<>]+|magnet:\?[^\s"'<>]+`)
	rePromoSize = regexp.MustCompile(`(?i)(?:免费领|赠送|扩容|网盘空间|手机空间|容量)\s*\d+\s*[GT]B?|\d+\s*[GT]B?\s*(?:空间|容量|流量)`)
	reTitlePfx  = regexp.MustCompile(`^(?:[\s🎬📺📽️🎞️🔥⭐️✨📌💎🔗📁📂]+|(?:资源名称|影片名称|影视名称|电影名称|剧集名称|名称|片名|标题|译名|资源|分享)\s*[:：]\s*)+`)
)

var passcodeStopwords = map[string]bool{
	"http": true, "https": true, "html": true, "null": true, "none": true, "true": true,
	"1080p": true, "2160p": true, "720p": true, "480p": true, "1080i": true,
	"remux": true, "bluray": true, "webdl": true, "webrip": true, "hdr10": true,
	"hevc": true, "x264": true, "x265": true, "h264": true, "h265": true,
	"mp4": true, "mkv": true, "epub": true, "mobi": true, "azw3": true,
	"quark": true, "baidu": true, "alipan": true, "xunlei": true,
}

// CleanAndExtractLink 剥离 URL 末尾无空格粘连的中文/编码尾巴/Markdown 括号，
// 从被截断尾巴及紧邻上下文中救援真实 4~8 位提取码，并生成跨镜像域名归一化的 CanonicalKey。
func CleanAndExtractLink(rawURL string, contextText string) (CleanedLink, bool) {
	s := html.UnescapeString(strings.TrimSpace(rawURL))
	if s == "" {
		return CleanedLink{}, false
	}

	loc := reURLStart.FindStringIndex(s)
	if loc == nil {
		return CleanedLink{}, false
	}
	s = s[loc[0]:]
	lower := strings.ToLower(s)

	if strings.HasPrefix(lower, "magnet:?") {
		return cleanMagnetLink(s)
	}
	if strings.HasPrefix(lower, "ed2k://") {
		return cleanEd2kLink(s)
	}

	cleanPart, tailDecoded := splitDirtyHTTPURL(s)
	if cleanPart == "" {
		return CleanedLink{}, false
	}

	u, err := url.Parse(cleanPart)
	if err != nil || u.Host == "" {
		return CleanedLink{}, false
	}
	sc := strings.ToLower(u.Scheme)
	if sc != "http" && sc != "https" {
		return CleanedLink{}, false
	}

	driveType, shareID, queryPass := parseDriveAndShareID(u)
	if driveType == "" || shareID == "" {
		return CleanedLink{}, false
	}

	passcode := queryPass
	if !isValidPasscode(passcode, true) {
		passcode = ""
	}
	if passcode == "" && tailDecoded != "" {
		passcode = rescuePasscodeFromTail(tailDecoded)
	}
	if passcode == "" && contextText != "" {
		passcode = rescuePasscodeFromContext(rawURL, cleanPart, shareID, html.UnescapeString(contextText))
	}

	canonicalURL := buildCanonicalShareURL(u, driveType, shareID, passcode)
	if !store.IsSafeShareURL(canonicalURL) {
		return CleanedLink{}, false
	}

	return CleanedLink{
		CanonicalKey: driveType + ":" + shareID,
		DriveType:    driveType,
		ShareID:      shareID,
		ShareURL:     canonicalURL,
		Passcode:     passcode,
	}, true
}

// ExtractAllCleanedLinks 从任意自由文本行或段落中扫描提取所有受支持的网盘/磁力链接及其各自紧邻提取码。
func ExtractAllCleanedLinks(text string) []CleanedLink {
	unescaped := html.UnescapeString(text)
	indices := reURLStart.FindAllStringIndex(unescaped, -1)
	if len(indices) == 0 {
		return nil
	}

	out := make([]CleanedLink, 0, len(indices))
	seen := make(map[string]int, len(indices))

	for i, loc := range indices {
		start := loc[0]
		end := len(unescaped)
		if i+1 < len(indices) {
			end = indices[i+1][0]
		}
		segment := unescaped[start:end]
		token := segment
		if ws := strings.IndexAny(token, " \t\r\n"); ws >= 0 {
			token = token[:ws]
		}

		cleaned, ok := CleanAndExtractLink(token, segment)
		if !ok {
			continue
		}
		if idx, exists := seen[cleaned.CanonicalKey]; exists {
			if out[idx].Passcode == "" && cleaned.Passcode != "" {
				out[idx].Passcode = cleaned.Passcode
				out[idx].ShareURL = ApplyPasscodeToURL(out[idx].DriveType, out[idx].ShareURL, cleaned.Passcode)
			}
			continue
		}
		seen[cleaned.CanonicalKey] = len(out)
		out = append(out, cleaned)
	}
	return out
}

// splitDirtyHTTPURL 在首个非 ASCII 字节、百分号编码中文/全角标点或 Markdown 尾括号处精准截断 URL，
// 同时把截断下来的尾巴解码还原供提取码救援器使用。
func splitDirtyHTTPURL(raw string) (cleanURL string, tailDecoded string) {
	schemeIdx := strings.Index(raw, "://")
	if schemeIdx <= 0 {
		return "", ""
	}
	scanStart := schemeIdx + 3
	cutIdx := len(raw)

	for i := scanStart; i < len(raw); {
		b := raw[i]
		// 1. 原始非 ASCII 字节（如直接粘连 UTF-8 中文或全角标点）或控制/空白字符
		if b <= 0x20 || b >= 0x7F {
			cutIdx = i
			break
		}
		// 2. Markdown / HTML / 引号括号粘连尾界符
		if isURLStopDelimiter(b) {
			cutIdx = i
			break
		}
		// 3. 百分号编码检测（识别 %E4~%EF 中文、%C2~%F4 全角符号、%20 空格及编码括号）
		if b == '%' {
			if i+2 >= len(raw) || !isHexChar(raw[i+1]) || !isHexChar(raw[i+2]) {
				cutIdx = i
				break
			}
			val := unhexByte(raw[i+1], raw[i+2])
			if val <= 0x20 || val >= 0x80 || isURLStopDelimiter(val) {
				cutIdx = i
				break
			}
			i += 3
			continue
		}
		i++
	}

	head := raw[:cutIdx]
	tail := raw[cutIdx:]

	// 仅剥离尾随标点与悬空 ? / &，绝不剥离合法分享码中可能出现的 - 或 _
	head = strings.TrimRight(head, ".,;:!?&")
	if len(head) <= scanStart {
		return "", ""
	}
	return head, decodePercentBestEffort(tail)
}

func isURLStopDelimiter(b byte) bool {
	switch b {
	case ')', ']', '}', '*', '<', '>', '"', '\'', '`', '|', '\\':
		return true
	default:
		return false
	}
}

func isHexChar(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func unhexByte(hi, lo byte) byte {
	return (hexNibble(hi) << 4) | hexNibble(lo)
}

func hexNibble(b byte) byte {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	default:
		return 0
	}
}

// decodePercentBestEffort 容错解码任意混合了 %XX 与明文的尾巴字符串。
func decodePercentBestEffort(s string) string {
	if s == "" || !strings.Contains(s, "%") {
		return s
	}
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == '%' && i+2 < len(s) && isHexChar(s[i+1]) && isHexChar(s[i+2]) {
			buf = append(buf, unhexByte(s[i+1], s[i+2]))
			i += 3
			continue
		}
		buf = append(buf, s[i])
		i++
	}
	return string(buf)
}

func cleanMagnetLink(raw string) (CleanedLink, bool) {
	m := reMagnet.FindStringSubmatch(raw)
	if len(m) < 2 {
		return CleanedLink{}, false
	}
	hash := strings.ToLower(m[1])
	// 截断磁力链接中可能粘连的中文或空白字符
	cut := len(raw)
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b >= 0x7F || isURLStopDelimiter(b) {
			cut = i
			break
		}
		if b == '%' && i+2 < len(raw) && isHexChar(raw[i+1]) && isHexChar(raw[i+2]) {
			val := unhexByte(raw[i+1], raw[i+2])
			// 磁力链接若无 &dn= 参数却在 btih 后直接粘连中文 %E6%8F%90，需截断
			if val >= 0x80 && !strings.Contains(strings.ToLower(raw[:i]), "&dn=") {
				cut = i
				break
			}
		}
	}
	shareURL := strings.TrimRight(raw[:cut], ".,;:!?&")
	if !strings.Contains(strings.ToLower(shareURL), "xt=urn:btih:") {
		shareURL = "magnet:?xt=urn:btih:" + hash
	}
	return CleanedLink{
		CanonicalKey: "magnet:" + hash,
		DriveType:    "magnet",
		ShareID:      hash,
		ShareURL:     shareURL,
	}, true
}

func cleanEd2kLink(raw string) (CleanedLink, bool) {
	m := reEd2k.FindStringSubmatch(raw)
	if len(m) < 4 {
		return CleanedLink{}, false
	}
	hash := strings.ToLower(m[3])
	shareURL := m[0]
	if !strings.HasSuffix(shareURL, "/") {
		shareURL += "/"
	}
	return CleanedLink{
		CanonicalKey: "ed2k:" + hash,
		DriveType:    "ed2k",
		ShareID:      hash,
		ShareURL:     shareURL,
	}, true
}

func parseDriveAndShareID(u *url.URL) (driveType string, shareID string, queryPass string) {
	host := strings.ToLower(u.Hostname())
	hostNoWWW := strings.TrimPrefix(host, "www.")
	path := strings.Trim(u.Path, "/")
	q := u.Query()

	firstQuery := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				return v
			}
		}
		return ""
	}

	switch {
	// 1. 百度网盘：pan.baidu.com/s/1xxx 或 /share/init?surl=xxx -> baidu:{id}（统一补齐 1 前缀归一化）
	case hostNoWWW == "pan.baidu.com" || hostNoWWW == "yun.baidu.com":
		pwd := firstQuery("pwd", "passcode", "password")
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			id = normalizeBaiduID(id)
			if id != "" {
				return "baidu", id, pwd
			}
		}
		if strings.HasPrefix(path, "share/init") {
			id := normalizeBaiduID(strings.TrimSpace(q.Get("surl")))
			if id != "" {
				return "baidu", id, pwd
			}
		}

	// 2. 夸克网盘：pan.quark.cn/s/{id} 或 pan.qoark.cn/s/{id} -> quark:{id}
	case hostNoWWW == "pan.quark.cn" || hostNoWWW == "pan.qoark.cn" || hostNoWWW == "quark.cn" || hostNoWWW == "qoark.cn":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			if id != "" {
				return "quark", id, firstQuery("pwd", "passcode", "password")
			}
		}

	// 3. 阿里云盘：alipan.com/s/{id} 或 aliyundrive.com/s/{id} -> aliyun:{id}
	case hostNoWWW == "alipan.com" || hostNoWWW == "aliyundrive.com":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			if id != "" {
				return "aliyun", id, firstQuery("pwd", "passcode", "password", "share_pwd")
			}
		}

	// 4. 123云盘：123pan.com / 123pan.cn / 123684 / 123865 / 123912 / 123592 / 123685 -> 123:{id}
	case is123PanHost(hostNoWWW):
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			id = strings.TrimSuffix(id, ".html")
			id = strings.TrimSuffix(id, ".htm")
			if id != "" {
				return "123", id, firstQuery("pwd", "SharePwd", "passcode", "password")
			}
		}

	// 5. 天翼云盘：cloud.189.cn/t/{id} 或 cloud.189.cn/web/share?code={id} -> tianyi:{id}
	case hostNoWWW == "cloud.189.cn" || hostNoWWW == "h5.cloud.189.cn":
		pwd := firstQuery("accessCode", "pwd", "passcode", "password")
		if strings.HasPrefix(path, "t/") {
			id := firstPathSeg(strings.TrimPrefix(path, "t/"))
			if id != "" {
				return "tianyi", id, pwd
			}
		}
		if code := strings.TrimSpace(q.Get("code")); code != "" {
			return "tianyi", firstPathSeg(code), pwd
		}
		frag := strings.Trim(u.Fragment, "/")
		if strings.HasPrefix(frag, "t/") {
			id := firstPathSeg(strings.TrimPrefix(frag, "t/"))
			if id != "" {
				return "tianyi", id, pwd
			}
		}

	// 6. 迅雷云盘：pan.xunlei.com/s/{id} -> xunlei:{id}
	case hostNoWWW == "pan.xunlei.com":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			if id != "" {
				return "xunlei", id, firstQuery("pwd", "pass_code", "passcode", "password")
			}
		}

	// 7. UC网盘：drive.uc.cn/s/{id} 或 fast.uc.cn/s/{id} -> uc:{id}
	case hostNoWWW == "drive.uc.cn" || hostNoWWW == "fast.uc.cn":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			if id != "" {
				return "uc", id, firstQuery("pwd", "passcode", "password")
			}
		}

	// 8. 115网盘：115.com/s/{id} / 115cdn.com/s/{id} / anxia.com/s/{id} -> 115:{id}
	case hostNoWWW == "115.com" || hostNoWWW == "115cdn.com" || hostNoWWW == "anxia.com":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			pwd := firstQuery("password", "pwd", "passcode")
			if pwd == "" && strings.Contains(u.Fragment, "password=") {
				if fv, err := url.ParseQuery(u.Fragment); err == nil {
					pwd = strings.TrimSpace(fv.Get("password"))
				}
			}
			if id != "" {
				return "115", id, pwd
			}
		}

	// 9. 移动云盘：caiyun.139.com / yun.139.com / caiyun.feixin.10086.cn -> mobile:{id}
	case hostNoWWW == "caiyun.139.com" || hostNoWWW == "yun.139.com" || hostNoWWW == "caiyun.feixin.10086.cn":
		pwd := firstQuery("pwd", "passwd", "password", "passcode")
		if hostNoWWW == "caiyun.feixin.10086.cn" {
			id := firstPathSeg(path)
			if id != "" && id != "portal" {
				return "mobile", id, pwd
			}
		}
		if strings.HasPrefix(path, "w/i/") {
			id := firstPathSeg(strings.TrimPrefix(path, "w/i/"))
			if id != "" {
				return "mobile", id, pwd
			}
		}
		if path == "m/i" && u.RawQuery != "" {
			rawQ := u.RawQuery
			if amp := strings.IndexByte(rawQ, '&'); amp >= 0 {
				rawQ = rawQ[:amp]
			}
			if !strings.Contains(rawQ, "=") && rawQ != "" {
				return "mobile", rawQ, pwd
			}
		}
		frag := strings.Trim(u.Fragment, "/")
		if idx := strings.Index(frag, "w/i/"); idx >= 0 {
			rest := frag[idx+len("w/i/"):]
			if qIdx := strings.IndexByte(rest, '?'); qIdx >= 0 {
				rest = rest[:qIdx]
			}
			id := firstPathSeg(rest)
			if id != "" {
				return "mobile", id, pwd
			}
		}

	// 10. PikPak：mypikpak.com/s/{id} -> pikpak:{id}
	case hostNoWWW == "mypikpak.com":
		if strings.HasPrefix(path, "s/") {
			id := firstPathSeg(strings.TrimPrefix(path, "s/"))
			if id != "" {
				return "pikpak", id, firstQuery("pwd", "passcode", "password")
			}
		}
	}

	return "", "", ""
}

func is123PanHost(hostNoWWW string) bool {
	switch hostNoWWW {
	case "123pan.com", "123pan.cn", "123684.com", "123865.com", "123912.com", "123592.com", "123685.com":
		return true
	default:
		return false
	}
}

func normalizeBaiduID(raw string) string {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) < 3 {
		return ""
	}
	if !strings.HasPrefix(id, "1") {
		id = "1" + id
	}
	return id
}

func firstPathSeg(p string) string {
	p = strings.TrimSpace(strings.Trim(p, "/"))
	if p == "" {
		return ""
	}
	if idx := strings.IndexByte(p, '/'); idx >= 0 {
		p = p[:idx]
	}
	// 分享码只包含安全 ASCII 标识字符
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			p = p[:i]
			break
		}
	}
	return strings.Trim(p, ".")
}

func buildCanonicalShareURL(orig *url.URL, driveType, shareID, passcode string) string {
	host := strings.ToLower(orig.Hostname())
	var base string
	switch driveType {
	case "baidu":
		base = "https://pan.baidu.com/s/" + shareID
	case "quark":
		base = "https://pan.quark.cn/s/" + shareID
	case "aliyun":
		base = "https://www.alipan.com/s/" + shareID
	case "123":
		if host == "" {
			host = "www.123pan.com"
		}
		base = "https://" + host + "/s/" + shareID
	case "tianyi":
		base = "https://cloud.189.cn/t/" + shareID
	case "xunlei":
		base = "https://pan.xunlei.com/s/" + shareID
	case "uc":
		if host != "fast.uc.cn" {
			host = "drive.uc.cn"
		}
		base = "https://" + host + "/s/" + shareID
	case "115":
		if host == "" {
			host = "115cdn.com"
		}
		base = "https://" + host + "/s/" + shareID
	case "mobile":
		if strings.Contains(host, "feixin.10086.cn") {
			base = "https://caiyun.feixin.10086.cn/" + shareID
		} else if strings.Contains(host, "yun.139.com") {
			base = "https://yun.139.com/shareweb/#/w/i/" + shareID
		} else {
			base = "https://caiyun.139.com/w/i/" + shareID
		}
	case "pikpak":
		base = "https://mypikpak.com/s/" + shareID
	default:
		base = orig.String()
	}
	return ApplyPasscodeToURL(driveType, base, passcode)
}

// ApplyPasscodeToURL 将提取码按各网盘原生免填参数写回标准分享链接。
func ApplyPasscodeToURL(driveType, shareURL, passcode string) string {
	passcode = strings.TrimSpace(passcode)
	if passcode == "" || shareURL == "" {
		return shareURL
	}
	u, err := url.Parse(shareURL)
	if err != nil {
		return shareURL
	}
	q := u.Query()
	switch driveType {
	case "baidu", "quark", "xunlei", "uc":
		q.Set("pwd", passcode)
		u.RawQuery = q.Encode()
		return u.String()
	case "115":
		q.Set("password", passcode)
		u.RawQuery = q.Encode()
		return u.String()
	default:
		return shareURL
	}
}

func rescuePasscodeFromTail(tailDecoded string) string {
	if m := reLabeledPasscode.FindStringSubmatch(tailDecoded); len(m) >= 2 {
		if isValidPasscode(m[1], true) {
			return m[1]
		}
	}
	if m := reTailBareCode.FindStringSubmatch(tailDecoded); len(m) >= 2 {
		if isValidPasscode(m[1], false) {
			return m[1]
		}
	}
	return ""
}

func rescuePasscodeFromContext(rawURL, cleanURL, shareID, ctxText string) string {
	ctxText = strings.TrimSpace(ctxText)
	if ctxText == "" {
		return ""
	}

	window := ""
	anchors := []string{rawURL, cleanURL}
	if idx := strings.Index(cleanURL, "://"); idx >= 0 {
		anchors = append(anchors, cleanURL[idx+3:])
	}
	if len(shareID) >= 5 {
		anchors = append(anchors, shareID)
	}

	for _, anchor := range anchors {
		if anchor == "" {
			continue
		}
		pos := strings.Index(ctxText, anchor)
		if pos < 0 {
			continue
		}
		rest := ctxText[pos+len(anchor):]
		if nextLoc := reURLStart.FindStringIndex(rest); nextLoc != nil {
			rest = rest[:nextLoc[0]]
		}
		window = truncateUTF8Bytes(rest, 140)
		break
	}

	if window == "" {
		// 短单行上下文且不含多条链接时，允许整段扫描带引导词的提取码
		if len(ctxText) <= 160 && len(reURLStart.FindAllStringIndex(ctxText, 3)) <= 1 {
			window = ctxText
		}
	}
	if window == "" {
		return ""
	}
	if m := reContextCode.FindStringSubmatch(window); len(m) >= 2 {
		if isValidPasscode(m[1], true) {
			return m[1]
		}
	}
	return ""
}

func isValidPasscode(code string, hasExplicitLabel bool) bool {
	code = strings.TrimSpace(code)
	if len(code) < 4 || len(code) > 8 {
		return false
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	lower := strings.ToLower(code)
	if lower == "http" || lower == "https" || lower == "html" || lower == "null" || lower == "none" {
		return false
	}
	if !hasExplicitLabel && passcodeStopwords[lower] {
		return false
	}
	return true
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := s[:maxBytes]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b
}

// IsSynopsisLine 判断文本行是否为「简介：/剧情简介：」开头的长剧情摘要段落而非真实片名标题。
func IsSynopsisLine(s string) bool {
	t := strings.TrimLeft(strings.TrimSpace(s), " \t🎬📺📽️🎞️🔥⭐️✨📌💎🔗📁📂-—|·")
	for _, pfx := range []string{
		"简介:", "简介：", "剧情简介:", "剧情简介：", "内容简介:", "内容简介：",
		"故事简介:", "故事简介：", "影片简介:", "影片简介：", "剧情:", "剧情：",
	} {
		if strings.HasPrefix(t, pfx) {
			return true
		}
	}
	return false
}

// CleanResourceTitle 净化资源标题：剔除 URL、冗余前缀和无意义网盘泛化词（多行文本优先跳过「简介：」摘要行取真实片名行）。
func CleanResourceTitle(raw string) string {
	s := html.UnescapeString(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	// 若包含换行，优先取首个非空、非纯链接且非「简介：」段落的真实片名行
	if strings.ContainsAny(s, "\r\n") {
		var fallbackSynopsis string
		for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			cand := cleanSingleLineTitle(line)
			if isGarbageTitle(cand) {
				continue
			}
			if IsSynopsisLine(cand) {
				if fallbackSynopsis == "" {
					fallbackSynopsis = cand
				}
				continue
			}
			return cand
		}
		if fallbackSynopsis != "" {
			return fallbackSynopsis
		}
	}
	return cleanSingleLineTitle(s)
}

func cleanSingleLineTitle(line string) string {
	s := strings.TrimSpace(line)
	if s == "" {
		return ""
	}
	// 剥离行中混入的 http/magnet 链接及紧随其后的提取码尾巴
	if loc := reURLStart.FindStringIndex(s); loc != nil {
		if loc[0] > 0 {
			s = strings.TrimSpace(s[:loc[0]])
		} else {
			return ""
		}
	}
	s = reTitlePfx.ReplaceAllString(s, "")
	s = strings.TrimSpace(strings.Trim(s, "-—|·:："))
	if utf8.RuneCountInString(s) > 120 {
		runes := []rune(s)
		s = string(runes[:120])
	}
	return s
}

func isGarbageTitle(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" || utf8.RuneCountInString(t) < 2 {
		return true
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "magnet:") {
		return true
	}
	cleaned := strings.Trim(lower, " :：[]【】()（）1234567890.-—_👉🔗⬇️")
	if cleaned == "" {
		return true
	}
	genericExact := []string{
		"点击查看", "点击获取", "点击链接", "点击下载", "点击保存", "点击转存", "点击进入",
		"点此直达", "点此获取", "点此下载", "点此查看", "点此保存", "点我下载", "点我获取",
		"立即保存", "立即下载", "立即获取", "立即查看", "高速下载", "免费下载", "网盘下载", "云盘下载",
		"网盘链接", "资源链接", "分享链接", "下载链接", "直达链接", "备用链接",
		"百度网盘", "夸克网盘", "阿里云盘", "123云盘", "123网盘", "迅雷云盘", "天翼云盘",
		"uc网盘", "115网盘", "移动云盘", "百度", "夸克", "阿里", "迅雷", "天翼",
		"链接", "地址", "下载", "直达", "保存", "转存", "获取", "查看", "自取", "入口",
		"提取码", "访问码", "密码",
	}
	for _, g := range genericExact {
		if cleaned == g {
			return true
		}
	}
	// 短行动号召按钮文本（如 "123云盘下载"、"夸克极速保存"、"点此直达资源"）
	if utf8.RuneCountInString(cleaned) <= 8 {
		for _, kw := range []string{"点此", "点击", "点我", "网盘下载", "云盘下载", "立即保存", "立即下载", "马上保存"} {
			if strings.Contains(cleaned, kw) {
				return true
			}
		}
	}
	return false
}

func titleCompletenessScore(title string) int {
	t := strings.TrimSpace(title)
	if isGarbageTitle(t) {
		return 0
	}
	// 「简介：」剧情摘要段落优先级必须低于任何正常片名，绝不允许合并时覆盖真实片名
	if IsSynopsisLine(t) {
		return 5
	}
	rc := utf8.RuneCountInString(t)
	score := 20
	if rc >= 4 && rc <= 85 {
		score += rc
	} else if rc > 85 {
		score += 65
	} else {
		score += rc * 3
	}
	score += len(ExtractQualityTags(t)) * 8
	hasCJKOrAlpha := false
	for _, r := range t {
		if unicode.Is(unicode.Han, r) || unicode.IsLetter(r) {
			hasCJKOrAlpha = true
			break
		}
	}
	if hasCJKOrAlpha {
		score += 15
	}
	return score
}

// ExtractQualityTags 从标题与说明中提取标准化画质、音效、字幕及完结标签。
func ExtractQualityTags(texts ...string) []string {
	joined := strings.ToLower(strings.Join(texts, " "))
	if strings.TrimSpace(joined) == "" {
		return []string{}
	}

	type rule struct {
		label string
		match func(string) bool
	}
	rules := []rule{
		{"4K", func(s string) bool {
			return containsAnyToken(s, "4k", "2160p", "uhd", "3840x2160")
		}},
		{"1080P", func(s string) bool {
			return containsAnyToken(s, "1080p", "1080i", "fhd", "1920x1080")
		}},
		{"720P", func(s string) bool {
			return containsAnyToken(s, "720p")
		}},
		{"REMUX", func(s string) bool {
			return containsAnyToken(s, "remux")
		}},
		{"原盘", func(s string) bool {
			return containsAnyToken(s, "原盘", "bluray", "blu-ray", "bdmv", "bdrip", "uhd原盘")
		}},
		{"杜比视界", func(s string) bool {
			return containsAnyToken(s, "杜比视界", "dolby vision", "dolbyvision", "dovi", ".dv.")
		}},
		{"HDR", func(s string) bool {
			return containsAnyToken(s, "hdr", "hdr10", "hdr10+")
		}},
		{"杜比全景声", func(s string) bool {
			return containsAnyToken(s, "全景声", "atmos", "truehd", "dts-hd", "dtshd")
		}},
		{"高码", func(s string) bool {
			return containsAnyToken(s, "高码", "60fps", "60帧", "120帧", "hq")
		}},
		{"中字", func(s string) bool {
			return containsAnyToken(s, "中字", "中英", "简繁", "双语", "内封字幕", "特效字幕", "官方中字", "国粤")
		}},
		{"国语", func(s string) bool {
			return containsAnyToken(s, "国语", "国配", "台配", "粤语")
		}},
		{"全集", func(s string) bool {
			return containsAnyToken(s, "全集", "完结", "全季", "合集")
		}},
	}

	tags := make([]string, 0, 6)
	has4K := false
	for _, r := range rules {
		if !r.match(joined) {
			continue
		}
		if r.label == "4K" {
			has4K = true
		}
		if r.label == "1080P" && has4K {
			continue
		}
		tags = append(tags, r.label)
	}
	return tags
}

func containsAnyToken(s string, tokens ...string) bool {
	for _, tk := range tokens {
		if strings.Contains(s, tk) {
			return true
		}
	}
	return false
}

// ExtractFileSize 从文本中解析文件体积字节数与友好展示标签（如 "18.5 GB"），自动剥离 URL 分享码与网盘扩容广告噪声。
func ExtractFileSize(texts ...string) (int64, string) {
	for _, raw := range texts {
		t := reInlineURL.ReplaceAllString(raw, " ")
		t = rePromoSize.ReplaceAllString(t, " ")
		m := reFileSize.FindStringSubmatch(t)
		if len(m) < 3 {
			continue
		}
		val, err := strconv.ParseFloat(m[1], 64)
		if err != nil || val <= 0 || val > 50000 {
			continue
		}
		unit := strings.ToUpper(m[2])
		var mult float64
		var normUnit string
		switch unit {
		case "TB", "T":
			mult = 1024 * 1024 * 1024 * 1024
			normUnit = "TB"
		case "GB", "G":
			mult = 1024 * 1024 * 1024
			normUnit = "GB"
		case "MB":
			mult = 1024 * 1024
			normUnit = "MB"
		default:
			continue
		}
		bytes := int64(math.Round(val * mult))
		label := fmt.Sprintf("%s %s", strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", val), "0"), "."), normUnit)
		return bytes, label
	}
	return 0, ""
}

// MergeResource 合并具有相同 CanonicalKey 的两条资源，保留最完整的真实片名标题并补全缺失字段。
func MergeResource(existing, incoming store.Resource) store.Resource {
	merged := existing

	if titleCompletenessScore(incoming.Title) > titleCompletenessScore(merged.Title) {
		merged.Title = incoming.Title
	}
	if merged.Description == "" && incoming.Description != "" {
		merged.Description = incoming.Description
	} else if len(incoming.Description) > len(merged.Description) && len(merged.Description) < 80 && len(incoming.Description) <= 450 {
		merged.Description = incoming.Description
	}

	if merged.Passcode == "" && incoming.Passcode != "" {
		merged.Passcode = incoming.Passcode
		merged.ShareURL = ApplyPasscodeToURL(merged.DriveType, merged.ShareURL, incoming.Passcode)
	}
	if merged.FileSizeBytes <= 0 && incoming.FileSizeBytes > 0 {
		merged.FileSizeBytes = incoming.FileSizeBytes
		merged.SizeLabel = incoming.SizeLabel
	}
	if merged.SizeLabel == "" && incoming.SizeLabel != "" {
		merged.SizeLabel = incoming.SizeLabel
	}
	merged.QualityTags = mergeUniqueStrings(merged.QualityTags, incoming.QualityTags)

	if merged.PosterURL == "" && incoming.PosterURL != "" {
		merged.PosterURL = store.StripImageProxyURL(incoming.PosterURL)
	}
	if merged.Source == "" && incoming.Source != "" {
		merged.Source = incoming.Source
		merged.SourceDisplay = store.FriendlySourceLabel(incoming.Source)
	}
	if merged.PublishedAt == "" || (incoming.PublishedAt > merged.PublishedAt && len(incoming.PublishedAt) == len(merged.PublishedAt)) {
		if incoming.PublishedAt != "" {
			merged.PublishedAt = incoming.PublishedAt
		}
	}
	if (merged.CheckStatus == "" || merged.CheckStatus == "unchecked") && incoming.CheckStatus != "" && incoming.CheckStatus != "unchecked" {
		merged.CheckStatus = incoming.CheckStatus
		merged.CheckSummary = incoming.CheckSummary
		merged.CheckedAt = incoming.CheckedAt
	}
	if incoming.Saved {
		merged.Saved = true
	}
	if incoming.Clicks > merged.Clicks {
		merged.Clicks = incoming.Clicks
	}
	return merged
}

func mergeUniqueStrings(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		t := strings.TrimSpace(s)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, s := range b {
		t := strings.TrimSpace(s)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}
