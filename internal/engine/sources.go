package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	psmodel "pansou/model"

	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

const maxUpstreamBodyBytes = 4 << 20 // 4 MiB

var (
	reBGImageURL   = regexp.MustCompile(`(?i)background-image\s*:\s*url\(['"]?(https?://[^'")\s]+)['"]?\)`)
	reListIndexPfx = regexp.MustCompile(`^\s*(?:[\[(【（]?\d{1,3}[\])】）.、:：]\s*|[①②③④⑤⑥⑦⑧⑨⑩⑪⑫]\s*|[-•▪▫]\s*)`)
	reMetaOnlyLine = regexp.MustCompile(`(?i)^\s*(?:提取码|访问码|密码|口令|大小|体积|文件大小|格式|字幕|画质|分辨率|标签|导演|主演|编剧|类型|地区|制片国家|语言|上映|首播|集数|片长|豆瓣|imdb|评分)\s*[:：]`)
	reDriveTagPfx  = regexp.MustCompile(`(?i)^\s*(?:百度网盘|百度云盘|百度云|百度|夸克网盘|夸克云盘|夸克|阿里云盘|阿里网盘|阿里|123云盘|123网盘|123|天翼云盘|天翼网盘|天翼|迅雷云盘|迅雷网盘|迅雷|uc网盘|uc云盘|uc|115网盘|115|移动云盘|移动|pikpak|磁力链接|磁力|链接|地址|网盘链接|下载链接|分享链接)\s*[:：\-—]?\s*`)
)

type rawAnchor struct {
	href    string
	text    string
	lineIdx int
}

type parsedTGPost struct {
	postID      string
	publishedAt string
	posterURL   string
	lines       []string
	anchors     []rawAnchor
}

// fetchTelegramChannel 抓取单个 Telegram 公开频道搜索预览页并解析为候选资源。
func (e *Engine) fetchTelegramChannel(ctx context.Context, client *http.Client, channelID string, keyword string, timeout time.Duration) ([]store.Resource, error) {
	ch := store.NormalizeChannelID(channelID)
	if ch == "" {
		return nil, fmt.Errorf("无效的频道名: %s", channelID)
	}
	if timeout <= 0 {
		timeout = 8 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base := strings.TrimRight(e.tgBaseURL, "/")
	targetURL := base + "/" + url.PathEscape(ch)
	if strings.TrimSpace(keyword) != "" {
		targetURL += "?q=" + url.QueryEscape(strings.TrimSpace(keyword))
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("频道 @%s 返回 HTTP %d", ch, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes))
	if err != nil {
		return nil, err
	}

	return ParseTelegramHTML(string(body), ch), nil
}

// ParseTelegramHTML 解析 Telegram 网页版公开频道 HTML，按行级作用域精准匹配每条网盘链接的独立片名与提取码。
func ParseTelegramHTML(rawHTML string, channelID string) []store.Resource {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return nil
	}

	var posts []parsedTGPost
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && hasHTMLClass(n, "tgme_widget_message_wrap") {
			if p, ok := extractTGPostFromWrap(n); ok {
				posts = append(posts, p)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	source := "tg:" + channelID
	var out []store.Resource
	for _, p := range posts {
		items := buildResourcesFromLinesAndAnchors(p.lines, p.anchors, source, p.posterURL, p.publishedAt)
		out = append(out, items...)
	}
	return out
}

func extractTGPostFromWrap(wrap *html.Node) (parsedTGPost, bool) {
	var post parsedTGPost
	msgNode := findDescendantByClass(wrap, "tgme_widget_message")
	if msgNode == nil {
		return post, false
	}
	post.postID = getHTMLAttr(msgNode, "data-post")

	// 提取发布时间
	if dateWrap := findDescendantByClass(msgNode, "tgme_widget_message_date"); dateWrap != nil {
		if timeNode := findDescendantByTag(dateWrap, "time"); timeNode != nil {
			dt := strings.TrimSpace(getHTMLAttr(timeNode, "datetime"))
			post.publishedAt = normalizeDatetimeStr(dt)
		}
	}

	// 提取消息海报图
	if photoNode := findDescendantByClass(msgNode, "tgme_widget_message_photo_wrap"); photoNode != nil {
		style := getHTMLAttr(photoNode, "style")
		if m := reBGImageURL.FindStringSubmatch(style); len(m) >= 2 {
			post.posterURL = store.StripImageProxyURL(m[1])
		}
	}

	// 提取正文行与带行号的超链接
	var lines []string
	var curLine strings.Builder
	flushLine := func() {
		lines = append(lines, strings.TrimSpace(curLine.String()))
		curLine.Reset()
	}

	if textNode := findDescendantByClass(msgNode, "tgme_widget_message_text"); textNode != nil {
		var collectText func(*html.Node)
		collectText = func(n *html.Node) {
			switch n.Type {
			case html.TextNode:
				parts := strings.Split(strings.ReplaceAll(n.Data, "\r\n", "\n"), "\n")
				for i, part := range parts {
					if i > 0 {
						flushLine()
					}
					curLine.WriteString(part)
				}
			case html.ElementNode:
				tag := strings.ToLower(n.Data)
				if tag == "br" {
					flushLine()
					return
				}
				isBlock := tag == "p" || tag == "div" || tag == "li"
				if isBlock && curLine.Len() > 0 {
					flushLine()
				}
				if tag == "a" {
					href := strings.TrimSpace(getHTMLAttr(n, "href"))
					aText := strings.TrimSpace(extractPlainText(n))
					lineIdx := len(lines)
					if href != "" && !strings.HasPrefix(href, "?q=") && !strings.HasPrefix(href, "#") {
						post.anchors = append(post.anchors, rawAnchor{
							href:    href,
							text:    aText,
							lineIdx: lineIdx,
						})
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					collectText(c)
				}
				if isBlock && curLine.Len() > 0 {
					flushLine()
				}
			}
		}
		collectText(textNode)
		if curLine.Len() > 0 {
			flushLine()
		}
	}

	// 提取行内按钮链接 (.tgme_widget_message_inline_keyboard a[href])
	if kbNode := findDescendantByClass(msgNode, "tgme_widget_message_inline_keyboard"); kbNode != nil {
		var walkKB func(*html.Node)
		walkKB = func(n *html.Node) {
			if n.Type == html.ElementNode && strings.EqualFold(n.Data, "a") {
				href := strings.TrimSpace(getHTMLAttr(n, "href"))
				btnText := strings.TrimSpace(extractPlainText(n))
				if href != "" {
					lineIdx := len(lines)
					if btnText != "" {
						lines = append(lines, btnText)
					}
					post.anchors = append(post.anchors, rawAnchor{
						href:    href,
						text:    btnText,
						lineIdx: lineIdx,
					})
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walkKB(c)
			}
		}
		walkKB(kbNode)
	}

	if len(lines) == 0 && len(post.anchors) == 0 {
		return post, false
	}
	post.lines = lines
	return post, true
}

type positionedLink struct {
	cleaned    CleanedLink
	lineIdx    int
	anchorText string
}

// buildResourcesFromLinesAndAnchors 根据带行号的链接与文本行构造资源列表：
// 多作品合集帖中每条链接独立回溯属于自己的作品标题，绝不串用其他作品标题。
func buildResourcesFromLinesAndAnchors(lines []string, anchors []rawAnchor, source, posterURL, publishedAt string) []store.Resource {
	var found []positionedLink
	idxByKey := make(map[string]int)

	lineContext := func(lineIdx int) string {
		if lineIdx < 0 || lineIdx >= len(lines) {
			return ""
		}
		ctx := lines[lineIdx]
		if lineIdx+1 < len(lines) && !lineHasLink(lines[lineIdx+1]) {
			ctx += "\n" + lines[lineIdx+1]
		}
		return ctx
	}

	addCandidate := func(cl CleanedLink, lineIdx int, anchorText string) {
		if pos, exists := idxByKey[cl.CanonicalKey]; exists {
			if found[pos].cleaned.Passcode == "" && cl.Passcode != "" {
				found[pos].cleaned.Passcode = cl.Passcode
				found[pos].cleaned.ShareURL = ApplyPasscodeToURL(found[pos].cleaned.DriveType, found[pos].cleaned.ShareURL, cl.Passcode)
			}
			if found[pos].anchorText == "" && anchorText != "" {
				found[pos].anchorText = anchorText
			}
			return
		}
		idxByKey[cl.CanonicalKey] = len(found)
		found = append(found, positionedLink{
			cleaned:    cl,
			lineIdx:    lineIdx,
			anchorText: anchorText,
		})
	}

	// 1. 先解析 HTML <a href="...">（最容易包含未显示在纯文本中的完整链接及粘连编码提取码）
	for _, a := range anchors {
		ctx := a.text
		if lctx := lineContext(a.lineIdx); lctx != "" {
			if ctx != "" {
				ctx += "\n" + lctx
			} else {
				ctx = lctx
			}
		}
		if cl, ok := CleanAndExtractLink(a.href, ctx); ok {
			addCandidate(cl, a.lineIdx, a.text)
		}
	}

	// 2. 再逐行扫描正文中的裸链接
	for i, line := range lines {
		if line == "" {
			continue
		}
		ctx := lineContext(i)
		for _, cl := range ExtractAllCleanedLinks(line) {
			if cl.Passcode == "" && ctx != line {
				if extra, ok := CleanAndExtractLink(cl.ShareURL, ctx); ok && extra.Passcode != "" {
					cl.Passcode = extra.Passcode
					cl.ShareURL = extra.ShareURL
				}
			}
			addCandidate(cl, i, "")
		}
	}

	if len(found) == 0 {
		return nil
	}

	// 标记哪些行仅仅承载超链接按钮（如 "夸克：<a href=... >点击获取</a> 提取码：xxxx"），回溯片名时应自动跳过
	anchorLineTexts := make(map[int][]string, len(anchors))
	for _, a := range anchors {
		if a.text != "" {
			anchorLineTexts[a.lineIdx] = append(anchorLineTexts[a.lineIdx], a.text)
		}
	}

	stripLineAnchors := func(idx int, raw string) string {
		s := raw
		for _, at := range anchorLineTexts[idx] {
			s = strings.Replace(s, at, " ", 1)
		}
		return strings.TrimSpace(s)
	}

	headline := findPostHeadlineWithStrip(lines, stripLineAnchors)
	fullDesc := summarizeLines(lines, 380)

	out := make([]store.Resource, 0, len(found))
	for _, item := range found {
		title := resolveTitleForLinkLineWithStrip(lines, item.lineIdx, item.anchorText, headline, item.cleaned.DriveType, stripLineAnchors)
		localDesc := buildScopedDescription(lines, item.lineIdx, fullDesc)
		sizeBytes, sizeLabel := ExtractFileSize(title, lineContext(item.lineIdx))
		tags := ExtractQualityTags(title, lineContext(item.lineIdx))

		res := store.Resource{
			ID:            store.ResourceIDFromCanonical(item.cleaned.CanonicalKey),
			CanonicalKey:  item.cleaned.CanonicalKey,
			Title:         title,
			Description:   localDesc,
			DriveType:     item.cleaned.DriveType,
			DriveLabel:    store.DriveLabel(item.cleaned.DriveType),
			ShareURL:      item.cleaned.ShareURL,
			Passcode:      item.cleaned.Passcode,
			FileSizeBytes: sizeBytes,
			SizeLabel:     sizeLabel,
			QualityTags:   tags,
			Source:        source,
			SourceDisplay: store.FriendlySourceLabel(source),
			PosterURL:     posterURL,
			CheckStatus:   "unchecked",
			PublishedAt:   publishedAt,
		}
		out = append(out, res)
	}
	return out
}

func resolveTitleForLinkLine(lines []string, lineIdx int, anchorText string, fallbackHeadline string, driveType string) string {
	return resolveTitleForLinkLineWithStrip(lines, lineIdx, anchorText, fallbackHeadline, driveType, nil)
}

func resolveTitleForLinkLineWithStrip(lines []string, lineIdx int, anchorText string, fallbackHeadline string, driveType string, stripFn func(int, string) string) string {
	// 1. 检查当前行剥掉链接、按钮锚文本和网盘前缀后是否自带独立片名（如 "1. 让子弹飞 (2010) 4K https://..."）
	if lineIdx >= 0 && lineIdx < len(lines) {
		cur := lines[lineIdx]
		if stripFn != nil {
			cur = stripFn(lineIdx, cur)
		} else if anchorText != "" {
			cur = strings.Replace(cur, anchorText, " ", 1)
		}
		if sameLine := extractCandidateWorkTitle(cur); sameLine != "" {
			return sameLine
		}
	}

	// 2. 向上回溯寻找紧邻该链接的最近作品标题行（跳过纯链接/按钮行和元数据辅助行）
	for j := lineIdx - 1; j >= 0; j-- {
		raw := strings.TrimSpace(lines[j])
		if raw == "" {
			continue
		}
		stripped := raw
		if stripFn != nil {
			stripped = stripFn(j, raw)
		}
		if lineIsOnlyLinkOrCode(raw) || lineIsOnlyLinkOrCode(stripped) || reMetaOnlyLine.MatchString(raw) {
			continue
		}
		if cand := extractCandidateWorkTitle(stripped); cand != "" {
			return cand
		}
	}

	// 3. 检查超链接锚文本本身是否为真实片名
	if cand := extractCandidateWorkTitle(anchorText); cand != "" {
		return cand
	}

	// 4. 回退消息主标题
	if fallbackHeadline != "" {
		return fallbackHeadline
	}
	return store.DriveLabel(driveType) + "分享资源"
}

func extractCandidateWorkTitle(rawLine string) string {
	s := strings.TrimSpace(rawLine)
	if s == "" || strings.HasPrefix(s, "#") {
		return ""
	}
	if loc := reURLStart.FindStringIndex(s); loc != nil {
		s = strings.TrimSpace(s[:loc[0]])
	}
	if idx := reLabeledPasscode.FindStringIndex(s); idx != nil && idx[0] > 0 {
		s = strings.TrimSpace(s[:idx[0]])
	}
	s = reListIndexPfx.ReplaceAllString(s, "")
	s = reDriveTagPfx.ReplaceAllString(s, "")
	s = CleanResourceTitle(s)
	if isGarbageTitle(s) || reMetaOnlyLine.MatchString(s) {
		return ""
	}
	return s
}

func lineHasLink(line string) bool {
	return reURLStart.MatchString(line)
}

func lineIsOnlyLinkOrCode(line string) bool {
	s := strings.TrimSpace(line)
	if s == "" {
		return true
	}
	if loc := reURLStart.FindStringIndex(s); loc != nil {
		before := strings.TrimSpace(s[:loc[0]])
		before = reDriveTagPfx.ReplaceAllString(before, "")
		before = reListIndexPfx.ReplaceAllString(before, "")
		if isGarbageTitle(before) {
			return true
		}
	}
	if reLabeledPasscode.MatchString(s) && len([]rune(s)) <= 24 {
		return true
	}
	return false
}

func findPostHeadline(lines []string) string {
	return findPostHeadlineWithStrip(lines, nil)
}

func findPostHeadlineWithStrip(lines []string, stripFn func(int, string) string) string {
	for i, line := range lines {
		stripped := line
		if stripFn != nil {
			stripped = stripFn(i, line)
		}
		if lineIsOnlyLinkOrCode(line) || lineIsOnlyLinkOrCode(stripped) || reMetaOnlyLine.MatchString(line) {
			continue
		}
		if cand := extractCandidateWorkTitle(stripped); cand != "" {
			return cand
		}
	}
	return ""
}

func buildScopedDescription(lines []string, lineIdx int, fullDesc string) string {
	if len(lines) <= 8 {
		return fullDesc
	}
	// 长合集消息保留上下文摘要，供详情展示与 mention 判定使用
	return fullDesc
}

func summarizeLines(lines []string, maxRunes int) string {
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		parts = append(parts, t)
	}
	joined := strings.Join(parts, "\n")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return joined
}

// convertPanSouResponse 将进程内或外部 PanSou 的 SearchResponse（Results + MergedByType）全量清洗归一化为 Resource。
func convertPanSouResponse(resp psmodel.SearchResponse) []store.Resource {
	var out []store.Resource

	for _, sr := range resp.Results {
		src := inferPanSouResultSource(sr)
		pubAt := ""
		if !sr.Datetime.IsZero() {
			pubAt = sr.Datetime.UTC().Format(time.RFC3339)
		}
		poster := firstSafePoster(sr.Images)

		rawLines := splitNormalizedLines(sr.Content)
		headline := CleanResourceTitle(sr.Title)
		if isGarbageTitle(headline) {
			headline = findPostHeadline(rawLines)
		}
		desc := summarizeLines(rawLines, 380)
		if desc == "" {
			desc = strings.TrimSpace(sr.Content)
		}

		if len(sr.Links) > 0 {
			for _, lk := range sr.Links {
				ctxText := sr.Content
				if strings.TrimSpace(lk.Password) != "" {
					ctxText = "提取码:" + strings.TrimSpace(lk.Password) + "\n" + ctxText
				}
				cl, ok := CleanAndExtractLink(lk.URL, ctxText)
				if !ok {
					continue
				}
				if cl.Passcode == "" && isValidPasscode(lk.Password, true) {
					cl.Passcode = strings.TrimSpace(lk.Password)
					cl.ShareURL = ApplyPasscodeToURL(cl.DriveType, cl.ShareURL, cl.Passcode)
				}

				title := ""
				if strings.TrimSpace(lk.WorkTitle) != "" {
					title = extractCandidateWorkTitle(lk.WorkTitle)
				}
				lineIdx := findLineIndexForLink(rawLines, lk.URL, cl.ShareID)
				if title == "" && lineIdx >= 0 {
					title = resolveTitleForLinkLine(rawLines, lineIdx, "", headline, cl.DriveType)
				}
				if title == "" {
					title = headline
				}
				if isGarbageTitle(title) {
					title = store.DriveLabel(cl.DriveType) + "分享资源"
				}

				lineCtx := ""
				if lineIdx >= 0 && lineIdx < len(rawLines) {
					lineCtx = rawLines[lineIdx]
				}
				szBytes, szLabel := ExtractFileSize(title, lineCtx)
				tags := ExtractQualityTags(title, lineCtx)
				if len(sr.Tags) > 0 {
					tags = mergeUniqueStrings(tags, ExtractQualityTags(strings.Join(sr.Tags, " ")))
				}

				out = append(out, store.Resource{
					ID:            store.ResourceIDFromCanonical(cl.CanonicalKey),
					CanonicalKey:  cl.CanonicalKey,
					Title:         title,
					Description:   desc,
					DriveType:     cl.DriveType,
					DriveLabel:    store.DriveLabel(cl.DriveType),
					ShareURL:      cl.ShareURL,
					Passcode:      cl.Passcode,
					FileSizeBytes: szBytes,
					SizeLabel:     szLabel,
					QualityTags:   tags,
					Source:        src,
					SourceDisplay: store.FriendlySourceLabel(src),
					PosterURL:     poster,
					CheckStatus:   "unchecked",
					PublishedAt:   pubAt,
				})
			}
		} else if sr.Content != "" {
			items := buildResourcesFromLinesAndAnchors(rawLines, nil, src, poster, pubAt)
			for i := range items {
				if isGarbageTitle(items[i].Title) && headline != "" {
					items[i].Title = headline
				}
			}
			out = append(out, items...)
		}
	}

	for _, links := range resp.MergedByType {
		for _, ml := range links {
			ctxText := ml.Note
			if strings.TrimSpace(ml.Password) != "" {
				ctxText = "提取码:" + strings.TrimSpace(ml.Password) + "\n" + ctxText
			}
			cl, ok := CleanAndExtractLink(ml.URL, ctxText)
			if !ok {
				continue
			}
			if cl.Passcode == "" && isValidPasscode(ml.Password, true) {
				cl.Passcode = strings.TrimSpace(ml.Password)
				cl.ShareURL = ApplyPasscodeToURL(cl.DriveType, cl.ShareURL, cl.Passcode)
			}

			noteLines := splitNormalizedLines(ml.Note)
			title := extractCandidateWorkTitle(ml.Note)
			if title == "" {
				title = findPostHeadline(noteLines)
			}
			if isGarbageTitle(title) {
				title = store.DriveLabel(cl.DriveType) + "分享资源"
			}
			desc := summarizeLines(noteLines, 380)
			pubAt := ""
			if !ml.Datetime.IsZero() {
				pubAt = ml.Datetime.UTC().Format(time.RFC3339)
			}
			src := strings.TrimSpace(ml.Source)
			if src == "" {
				src = "聚合资源站"
			}
			szBytes, szLabel := ExtractFileSize(title, ml.Note)
			tags := ExtractQualityTags(title, ml.Note)

			out = append(out, store.Resource{
				ID:            store.ResourceIDFromCanonical(cl.CanonicalKey),
				CanonicalKey:  cl.CanonicalKey,
				Title:         title,
				Description:   desc,
				DriveType:     cl.DriveType,
				DriveLabel:    store.DriveLabel(cl.DriveType),
				ShareURL:      cl.ShareURL,
				Passcode:      cl.Passcode,
				FileSizeBytes: szBytes,
				SizeLabel:     szLabel,
				QualityTags:   tags,
				Source:        src,
				SourceDisplay: store.FriendlySourceLabel(src),
				PosterURL:     firstSafePoster(ml.Images),
				CheckStatus:   "unchecked",
				PublishedAt:   pubAt,
			})
		}
	}

	return out
}

func inferPanSouResultSource(sr psmodel.SearchResult) string {
	ch := strings.TrimSpace(sr.Channel)
	if ch != "" {
		return "tg:" + strings.TrimPrefix(ch, "@")
	}
	uid := strings.TrimSpace(sr.UniqueID)
	for _, sep := range []string{"-", "_", ":"} {
		if idx := strings.Index(uid, sep); idx > 1 {
			prefix := uid[:idx]
			if isAlphaNumToken(prefix) {
				return "plugin:" + prefix
			}
		}
	}
	return "聚合资源站"
}

func isAlphaNumToken(s string) bool {
	if s == "" || len(s) > 24 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func findLineIndexForLink(lines []string, rawURL, shareID string) int {
	for i, l := range lines {
		if rawURL != "" && strings.Contains(l, rawURL) {
			return i
		}
		if len(shareID) >= 5 && strings.Contains(l, shareID) {
			return i
		}
	}
	return -1
}

func splitNormalizedLines(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	return strings.Split(norm, "\n")
}

func firstSafePoster(imgs []string) string {
	for _, img := range imgs {
		clean := store.StripImageProxyURL(img)
		if clean != "" {
			return clean
		}
	}
	return ""
}

func normalizeDatetimeStr(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return raw
}

// validateExtensionEndpoint 校验外部自定义源地址：允许合法公网 HTTP(S) URL 或显式本机环回地址（阻断云元数据与私网混淆 IP）。
func validateExtensionEndpoint(rawURL string) (*url.URL, bool, error) {
	if u, err := netrouter.ValidatePublicHTTPURL(rawURL); err == nil {
		return u, false, nil
	}
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return nil, false, errors.New("扩展源地址格式无效")
	}
	sc := strings.ToLower(u.Scheme)
	if sc != "http" && sc != "https" {
		return nil, false, errors.New("扩展源仅支持 http 或 https 协议")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return u, true, nil
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.Unmap().IsLoopback() {
		return u, true, nil
	}
	return nil, false, errors.New("扩展源仅允许公网地址或本机环回地址 (localhost / 127.0.0.1)")
}

// fetchExternalPanSou 拉取用户在设置页配置的外部聚合源。
func (e *Engine) fetchExternalPanSou(ctx context.Context, baseURL, keyword string, refresh bool) ([]store.Resource, error) {
	u, isLoopback, err := validateExtensionEndpoint(baseURL)
	if err != nil {
		return nil, err
	}

	baseStr := strings.TrimRight(u.String(), "/")
	searchURL := baseStr + "/api/search?kw=" + url.QueryEscape(keyword) + "&res=all&src=all"
	if refresh {
		searchURL += "&refresh=true"
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, searchURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ReelPan/1.0")

	client := e.clientForExtension(isLoopback)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("外部搜索源返回 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes))
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Code    int                     `json:"code"`
		Message string                  `json:"message"`
		Data    *psmodel.SearchResponse `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Data != nil {
		return convertPanSouResponse(*envelope.Data), nil
	}

	var directResp psmodel.SearchResponse
	if err := json.Unmarshal(body, &directResp); err == nil && (len(directResp.Results) > 0 || len(directResp.MergedByType) > 0) {
		return convertPanSouResponse(directResp), nil
	}

	return parseFlexibleWebhookPayload(body, "外部聚合源"), nil
}

// fetchCustomWebhook 拉取用户在设置页配置的自定义 Webhook 搜索源。
func (e *Engine) fetchCustomWebhook(ctx context.Context, cfg store.CustomWebhookConfig, keyword string) ([]store.Resource, error) {
	tpl := strings.TrimSpace(cfg.URLTemplate)
	if tpl == "" {
		return nil, nil
	}

	encodedKW := url.QueryEscape(keyword)
	target := tpl
	replaced := false
	for _, token := range []string{"{keyword}", "{kw}", "{q}", "%s"} {
		if strings.Contains(target, token) {
			target = strings.ReplaceAll(target, token, encodedKW)
			replaced = true
		}
	}
	if !replaced {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + "keyword=" + encodedKW
	}

	u, isLoopback, err := validateExtensionEndpoint(target)
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "ReelPan/1.0")

	client := e.clientForExtension(isLoopback)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("自定义搜索源返回 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes))
	if err != nil {
		return nil, err
	}

	srcName := strings.TrimSpace(cfg.Name)
	if srcName == "" {
		srcName = "自定义源"
	}
	return parseFlexibleWebhookPayload(body, "webhook:"+srcName), nil
}

func parseFlexibleWebhookPayload(body []byte, source string) []store.Resource {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil
	}

	type genericItem struct {
		Title       string   `json:"title"`
		Name        string   `json:"name"`
		Note        string   `json:"note"`
		Description string   `json:"description"`
		Content     string   `json:"content"`
		URL         string   `json:"url"`
		ShareURL    string   `json:"share_url"`
		Link        string   `json:"link"`
		Passcode    string   `json:"passcode"`
		Password    string   `json:"password"`
		Pwd         string   `json:"pwd"`
		PosterURL   string   `json:"poster_url"`
		PublishedAt string   `json:"published_at"`
		Tags        []string `json:"tags"`
	}

	convertGenericList := func(list []genericItem) []store.Resource {
		var out []store.Resource
		for _, it := range list {
			rawLink := firstNonEmpty(it.ShareURL, it.URL, it.Link)
			desc := firstNonEmpty(it.Description, it.Content, it.Note)
			pass := firstNonEmpty(it.Passcode, it.Password, it.Pwd)
			ctxText := desc
			if pass != "" {
				ctxText = "提取码:" + pass + "\n" + ctxText
			}
			if rawLink != "" {
				cl, ok := CleanAndExtractLink(rawLink, ctxText)
				if !ok {
					continue
				}
				if cl.Passcode == "" && isValidPasscode(pass, true) {
					cl.Passcode = pass
					cl.ShareURL = ApplyPasscodeToURL(cl.DriveType, cl.ShareURL, pass)
				}
				title := CleanResourceTitle(firstNonEmpty(it.Title, it.Name, it.Note))
				if isGarbageTitle(title) {
					title = store.DriveLabel(cl.DriveType) + "分享资源"
				}
				szBytes, szLabel := ExtractFileSize(title, desc)
				tags := mergeUniqueStrings(ExtractQualityTags(title, desc), ExtractQualityTags(strings.Join(it.Tags, " ")))
				out = append(out, store.Resource{
					ID:            store.ResourceIDFromCanonical(cl.CanonicalKey),
					CanonicalKey:  cl.CanonicalKey,
					Title:         title,
					Description:   summarizeLines(splitNormalizedLines(desc), 380),
					DriveType:     cl.DriveType,
					DriveLabel:    store.DriveLabel(cl.DriveType),
					ShareURL:      cl.ShareURL,
					Passcode:      cl.Passcode,
					FileSizeBytes: szBytes,
					SizeLabel:     szLabel,
					QualityTags:   tags,
					Source:        source,
					SourceDisplay: store.FriendlySourceLabel(source),
					PosterURL:     store.StripImageProxyURL(it.PosterURL),
					CheckStatus:   "unchecked",
					PublishedAt:   it.PublishedAt,
				})
			} else if desc != "" {
				out = append(out, buildResourcesFromLinesAndAnchors(splitNormalizedLines(it.Title+"\n"+desc), nil, source, store.StripImageProxyURL(it.PosterURL), it.PublishedAt)...)
			}
		}
		return out
	}

	var arr []genericItem
	if err := json.Unmarshal(body, &arr); err == nil && len(arr) > 0 {
		return convertGenericList(arr)
	}

	var wrapper struct {
		Items   []genericItem   `json:"items"`
		Results []genericItem   `json:"results"`
		List    []genericItem   `json:"list"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapper); err == nil {
		switch {
		case len(wrapper.Items) > 0:
			return convertGenericList(wrapper.Items)
		case len(wrapper.Results) > 0:
			return convertGenericList(wrapper.Results)
		case len(wrapper.List) > 0:
			return convertGenericList(wrapper.List)
		case len(wrapper.Data) > 0:
			var dataArr []genericItem
			if json.Unmarshal(wrapper.Data, &dataArr) == nil && len(dataArr) > 0 {
				return convertGenericList(dataArr)
			}
			var psResp psmodel.SearchResponse
			if json.Unmarshal(wrapper.Data, &psResp) == nil && (len(psResp.Results) > 0 || len(psResp.MergedByType) > 0) {
				return convertPanSouResponse(psResp)
			}
		}
	}

	// 纯文本/Markdown 兜底行级扫描
	return buildResourcesFromLinesAndAnchors(splitNormalizedLines(trimmed), nil, source, "", "")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// --- HTML DOM 辅助工具 ---

func getHTMLAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasHTMLClass(n *html.Node, className string) bool {
	cls := getHTMLAttr(n, "class")
	if cls == "" {
		return false
	}
	for _, c := range strings.Fields(cls) {
		if c == className {
			return true
		}
	}
	return false
}

func findDescendantByClass(root *html.Node, className string) *html.Node {
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && hasHTMLClass(c, className) {
			return c
		}
		if found := findDescendantByClass(c, className); found != nil {
			return found
		}
	}
	return nil
}

func findDescendantByTag(root *html.Node, tag string) *html.Node {
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, tag) {
			return c
		}
		if found := findDescendantByTag(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func extractPlainText(root *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "br") {
			b.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return b.String()
}
