package engine

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1518830942/reelpan/internal/store"
)

type matchTerm struct {
	raw        string
	fold       string
	compact    string
	baseScore  int
	isShortASC bool // <=3 字符的纯 ASCII 短词（如 "f1"），匹配时须满足单词边界
}

type seasonSpec struct {
	season        int
	baseCompacts  []string
	singleMatches []string // 单季等价紧凑串，如 "第八季", "第8季", "s08", "s8", "season8"
}

// QueryPlan 承载一次检索的关键词扩展计划与打分上下文。
type QueryPlan struct {
	RawKeyword    string
	Primary       matchTerm
	Variants      []matchTerm
	Aliases       []matchTerm
	Season        *seasonSpec
	AllowNonVideo bool
	FetchQueries  []string
}

var (
	reSeqChinese  = regexp.MustCompile(`^(.+?)\s*第\s*([一二三四五六七八九十\d]{1,2})\s*部(.*)$`)
	reSeqTrailing = regexp.MustCompile(`^(.+?[\p{Han}a-zA-Z])\s*([2-9]|10)$`)
	reSeqRoman    = regexp.MustCompile(`(?i)^(.+?[\p{Han}a-zA-Z])\s+(II|III|IV|V|VI|VII|VIII|IX)$`)

	reSeasonCN  = regexp.MustCompile(`^(.*?)\s*第\s*([一二三四五六七八九十百\d]{1,3})\s*季(.*)$`)
	reSeasonEN  = regexp.MustCompile(`(?i)^(.*?)(?:[\s._\-]+|\b)(?:season\s*(\d{1,2})|s0?(\d{1,2}))(?:[\s._\-]+.*|$)`)
	reRangeCN   = regexp.MustCompile(`(?:第)?\s*([一二三四五六七八九十\d]{1,2})\s*[-~～至到—]\s*([一二三四五六七八九十\d]{1,2})\s*季`)
	reRangeS    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s0?(\d{1,2})\s*[-~～至到—]\s*s?0?(\d{1,2})(?:$|[^a-z0-9])`)
	reTotalCN   = regexp.MustCompile(`(?:全|共|前|1[-~～至到])\s*([一二三四五六七八九十\d]{1,2})\s*季`)
	reAnySingle = regexp.MustCompile(`(?i)(?:第\s*([一二三四五六七八九十\d]{1,2})\s*季|(?:^|[^a-z0-9])s0?(\d{1,2})(?:$|[^a-z0-9\-~]))`)
)

var nonVideoIntentTokens = []string{
	"有声", "广播剧", "评书", "听书", "小说", "电子书", "漫画",
	"音乐", "原声", "ost", "课程", "教程", "epub", "mobi", "azw3", "pdf", "txt", "mp3", "flac",
}

var nonVideoResourceTokens = []string{
	"有声剧", "有声书", "有声小说", "有声读物", "多人有声", "喜马拉雅有声",
	"广播剧", "评书", "听书",
	"电子书", "精校版", "全本小说", "网文合集", "实体书扫描",
	".epub", ".mobi", ".azw3", ".pdf", ".txt", "epub+", "mobi+", "azw3+",
	"mp3全集", "mp3合集", "mp3版", "音频全集", "无损音乐", "原声大碟", "ost原声",
}

var videoSignalTokens = []string{
	"4k", "2160p", "1080p", "1080i", "720p", "remux", "bluray", "blu-ray",
	"原盘", "web-dl", "webdl", "webrip", "bdrip", "hdr", "杜比视界", "中字", "中英", ".mkv", ".mp4",
}

var benignTitlePrefixes = []string{
	"电影", "电视剧", "剧集", "动画", "动漫", "纪录片", "综艺", "短剧", "番剧",
	"新版", "老版", "经典", "高清", "超清", "蓝光", "国语", "粤语", "4k", "1080p",
}

var benignTitleSuffixes = []string{
	"电影", "电视剧", "全集", "合集", "完结", "全季", "原盘", "蓝光",
	"高清", "超清", "国语", "粤语", "中字", "双语", "未删减", "导演剪辑", "加长版", "收藏版",
}

var (
	reLeadingFansubTag = regexp.MustCompile(`[\[\]【】()（）「」][^\[\]【】()（）「」]{1,18}(?:字幕组|压制组|汉化组|译制组|影视|影院|电影网|资源站|资源网|分享|论坛|社区|出品|首发)[\[\]【】()（）「」]`)
	reGenericPrefixHan = regexp.MustCompile(`(?:电视剧|纪录片|导演剪辑|未删减|流媒体|高分|热门|最新|院线|获奖|官方|电影|剧集|动画|动漫|综艺|短剧|番剧|网剧|美剧|英剧|日剧|韩剧|泰剧|港剧|台剧|新版|老版|旧版|原版|经典|高清|超清|蓝光|原盘|收藏|珍藏|修复|加长|正式|中字|双字|中英|双语|国语|粤语|台配|国配|简繁|特效|字幕|内封|外挂|音轨|无水印|全集|合集|完结|全季|更新|连载|中国|大陆|国产|香港|台湾|华语|欧美|美国|英国|法国|德国|日本|韩国|印度|泰国|俄罗斯|西班牙|意大利|加拿大|澳大利亚|剧情|喜剧|动作|爱情|科幻|悬疑|惊悚|恐怖|犯罪|奇幻|冒险|灾难|战争|历史|传记|家庭|歌舞|音乐|武侠|古装|灵异|丧尸|豆瓣|奥斯卡|柏林|戛纳|威尼斯|大片|佳片|新片|老片|猛片|神作|力作|巨制|译制|版本|版|片|剧|年|部|季|集)`)
)

// BuildQueryPlan 根据用户输入关键词与别名构造搜索扩展与相关性打分计划。
func BuildQueryPlan(keyword string, aliases []string) *QueryPlan {
	kw := strings.TrimSpace(keyword)
	plan := &QueryPlan{
		RawKeyword:    kw,
		Primary:       makeMatchTerm(kw, 104),
		AllowNonVideo: hasNonVideoIntent(kw, aliases),
	}

	seenCompact := map[string]bool{}
	if plan.Primary.compact != "" {
		seenCompact[plan.Primary.compact] = true
	}

	fetchSeen := map[string]bool{}
	addFetch := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" || utf8.RuneCountInString(q) < 2 {
			return
		}
		k := strings.ToLower(q)
		if !fetchSeen[k] {
			fetchSeen[k] = true
			plan.FetchQueries = append(plan.FetchQueries, q)
		}
	}
	addFetch(kw)

	addVariant := func(s string, score int, alsoFetch bool) {
		mt := makeMatchTerm(s, score)
		if mt.compact == "" || seenCompact[mt.compact] {
			return
		}
		seenCompact[mt.compact] = true
		plan.Variants = append(plan.Variants, mt)
		if alsoFetch && len(plan.FetchQueries) < 3 {
			addFetch(s)
		}
	}

	// 1. 季数识别与双向改写（如 第五季 <-> S05，并开启单季兼容合集匹配）
	if base, season, ok := parseSeasonQuery(kw); ok && season > 0 {
		baseClean := strings.TrimSpace(base)
		baseComp := compactText(baseClean)
		if baseComp != "" {
			spec := &seasonSpec{
				season:        season,
				baseCompacts:  []string{baseComp},
				singleMatches: buildSingleSeasonTokens(season),
			}
			plan.Season = spec

			cnNum := intToChineseNum(season)
			addVariant(baseClean+" 第"+strconv.Itoa(season)+"季", 95, false)
			if cnNum != "" {
				addVariant(baseClean+" 第"+cnNum+"季", 95, false)
			}
			sPad := strconv.Itoa(season)
			if season < 10 {
				sPad = "0" + sPad
			}
			addVariant(baseClean+" S"+sPad, 95, true)
			addVariant(baseClean+" S"+strconv.Itoa(season), 95, false)
			addVariant(baseClean+" Season "+strconv.Itoa(season), 94, false)
			// 外发检索也补查剧名主体，便于捞回 "1-8季全" 合集包
			addFetch(baseClean)
		}
	}

	// 2. 续集改写（如 "沙丘 第二部" <-> "沙丘2" <-> "沙丘II"）
	if m := reSeqChinese.FindStringSubmatch(kw); len(m) >= 4 {
		base := strings.TrimSpace(m[1])
		num := parseChineseOrArabicInt(m[2])
		rest := strings.TrimSpace(m[3])
		if base != "" && num >= 1 && num <= 20 {
			numStr := strconv.Itoa(num)
			suffix := ""
			if rest != "" {
				suffix = " " + rest
			}
			addVariant(base+numStr+suffix, 94, true)
			addVariant(base+" "+numStr+suffix, 94, false)
			addVariant(base+"第"+numStr+"部"+suffix, 94, false)
			if cn := intToChineseNum(num); cn != "" {
				addVariant(base+"第"+cn+"部"+suffix, 94, false)
			}
			if rom := intToRoman(num); rom != "" {
				addVariant(base+" "+rom+suffix, 92, false)
			}
		}
	} else if m := reSeqTrailing.FindStringSubmatch(kw); len(m) >= 3 {
		base := strings.TrimSpace(m[1])
		num, _ := strconv.Atoi(m[2])
		if base != "" && num >= 2 && num <= 10 {
			if cn := intToChineseNum(num); cn != "" {
				addVariant(base+" 第"+cn+"部", 93, true)
				addVariant(base+"第"+cn+"部", 93, false)
			}
			addVariant(base+" 第"+strconv.Itoa(num)+"部", 93, false)
			if rom := intToRoman(num); rom != "" {
				addVariant(base+" "+rom, 91, false)
			}
		}
	} else if m := reSeqRoman.FindStringSubmatch(kw); len(m) >= 3 {
		base := strings.TrimSpace(m[1])
		num := romanToInt(m[2])
		if base != "" && num >= 2 && num <= 10 {
			addVariant(base+strconv.Itoa(num), 93, true)
			if cn := intToChineseNum(num); cn != "" {
				addVariant(base+" 第"+cn+"部", 93, false)
			}
		}
	}

	// 3. 主副标题冒号/破折号改写（如 "F1：狂飙飞车" -> "F1 狂飙飞车" / "狂飙飞车" / "F1"）
	for _, sep := range []string{"：", ":", "——", " - "} {
		if idx := strings.Index(kw, sep); idx > 0 {
			left := strings.TrimSpace(kw[:idx])
			right := strings.TrimSpace(kw[idx+len(sep):])
			if left != "" && right != "" {
				addVariant(left+" "+right, 96, true)
			}
			if utf8.RuneCountInString(compactText(right)) >= 2 {
				addVariant(right, 88, false)
			}
			if utf8.RuneCountInString(compactText(left)) >= 2 {
				addVariant(left, 86, true)
			}
			break
		}
	}

	// 4. 注入豆瓣/调用方别名（中文港台译名优先于英文拉丁别名，英文别名优先于假名等小语种原名）
	orderedAliases := sortAliasesForPlan(aliases)
	for _, al := range orderedAliases {
		al = strings.TrimSpace(al)
		if al == "" {
			continue
		}
		alBaseScore := 89
		if containsHan(al) {
			alBaseScore = 95
		}
		mt := makeMatchTerm(al, alBaseScore)
		if mt.compact == "" || seenCompact[mt.compact] {
			continue
		}
		seenCompact[mt.compact] = true
		plan.Aliases = append(plan.Aliases, mt)
		if plan.Season != nil {
			alBase, _, hasS := parseSeasonQuery(al)
			bc := compactText(al)
			if hasS && compactText(alBase) != "" {
				bc = compactText(alBase)
			}
			if bc != "" {
				plan.Season.baseCompacts = appendUniqueStr(plan.Season.baseCompacts, bc)
			}
		}
		if len(plan.FetchQueries) < 3 && utf8.RuneCountInString(al) >= 2 {
			addFetch(al)
		}
	}

	return plan
}

func sortAliasesForPlan(aliases []string) []string {
	if len(aliases) <= 1 {
		return aliases
	}
	var cjk, ascii, other []string
	for _, raw := range aliases {
		a := strings.TrimSpace(raw)
		if a == "" {
			continue
		}
		switch {
		case containsHan(a):
			cjk = append(cjk, a)
		case isPureASCIIText(a):
			ascii = append(ascii, a)
		default:
			other = append(other, a)
		}
	}
	out := make([]string, 0, len(aliases))
	out = append(out, cjk...)
	out = append(out, ascii...)
	out = append(out, other...)
	return out
}

func isPureASCIIText(s string) bool {
	hasAlpha := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= 0x80 {
			return false
		}
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			hasAlpha = true
		}
	}
	return hasAlpha
}

// ScoreAndClassifyResource 严格基于资源自身最终展示的 Title 与 Description 独立计算分数与分级（绝不借分）。
func ScoreAndClassifyResource(res store.Resource, plan *QueryPlan) (store.Resource, bool) {
	if plan == nil {
		return res, true
	}

	title := strings.TrimSpace(res.Title)
	desc := strings.TrimSpace(res.Description)

	if len(res.QualityTags) == 0 {
		res.QualityTags = ExtractQualityTags(title)
	}
	if res.FileSizeBytes <= 0 {
		if sz, label := ExtractFileSize(title, desc); sz > 0 {
			res.FileSizeBytes = sz
			if res.SizeLabel == "" {
				res.SizeLabel = label
			}
		}
	}

	// 若标题本身其实是「简介：...」开头的长剧情摘要（例如文中提到“在冷藏库内发现了尸体”），按简介提及评估而非主片名命中
	synopsisAsTitle := IsSynopsisLine(title)

	var (
		titleScore     int
		titleMatched   bool
		seasonConflict bool
	)
	if !synopsisAsTitle {
		titleScore, titleMatched, seasonConflict = evaluateTextMatch(title, plan, true)
	}

	var baseScore int
	var level string

	if titleMatched && !seasonConflict {
		level = "primary"
		baseScore = titleScore
	} else {
		// Title 未命中（或为剧情简介行 / 季数明确冲突），回退检查简介文本是否顺带提及
		_, descMatched, _ := evaluateTextMatch(desc, plan, false)
		if !descMatched && synopsisAsTitle {
			_, descMatched, _ = evaluateTextMatch(title, plan, false)
		}
		if !descMatched && !(titleMatched && seasonConflict) {
			return res, false
		}
		level = "mention"
		baseScore = 48
	}

	nonVideo := !plan.AllowNonVideo && isNonVideoResource(title, desc)

	score := baseScore
	if level == "primary" {
		score += qualityBonus(res)
		if nonVideo {
			// R-06 硬规则：非影视载体直接扣减 45 分，排到所有正片影视资源之后
			score -= 45
		}
	} else {
		// mention 基础分与画质微调严格封顶 52 分
		bonus := qualityBonus(res) / 4
		if bonus > 4 {
			bonus = 4
		}
		score += bonus
		if score > 52 {
			score = 52
		}
		if nonVideo {
			score -= 25
		}
	}

	switch res.CheckStatus {
	case "ok":
		if level == "primary" {
			score += 15
		} else if score+4 <= 55 {
			score += 4
		}
	case "locked":
		score -= 6
	case "bad":
		score -= 80
	}

	if score < 1 {
		score = 1
	}

	res.Score = score
	res.MatchLevel = level
	res.DriveLabel = store.DriveLabel(res.DriveType)
	res.SourceDisplay = store.FriendlySourceLabel(res.Source)
	return res, true
}

// SortResources 对检索结果执行确定性影视优先排序。
func SortResources(items []store.Resource, allowNonVideo bool) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]

		// 1. 已确认失效 (bad) 的链接一律置底
		aBad := a.CheckStatus == "bad"
		bBad := b.CheckStatus == "bad"
		if aBad != bBad {
			return !aBad
		}

		// 2. primary 标题命中永远优先于 mention 仅简介提及
		aPrimary := a.MatchLevel != "mention"
		bPrimary := b.MatchLevel != "mention"
		if aPrimary != bPrimary {
			return aPrimary
		}

		// 3. 当用户并非搜索有声/小说/电子书时，正片影视永远排在非影视载体之前
		if !allowNonVideo && aPrimary && bPrimary {
			aNonVid := isNonVideoResource(a.Title, a.Description)
			bNonVid := isNonVideoResource(b.Title, b.Description)
			if aNonVid != bNonVid {
				return !aNonVid
			}
		}

		// 4. 按综合相关性与画质得分降序
		if a.Score != b.Score {
			return a.Score > b.Score
		}

		// 5. 已验活 (ok) 优先
		aOK := a.CheckStatus == "ok"
		bOK := b.CheckStatus == "ok"
		if aOK != bOK {
			return aOK
		}

		// 6. 发布时间与更新时间降序
		if a.PublishedAt != b.PublishedAt {
			return a.PublishedAt > b.PublishedAt
		}
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return a.CanonicalKey < b.CanonicalKey
	})
}

func evaluateTextMatch(text string, plan *QueryPlan, isTitle bool) (score int, matched bool, seasonConflict bool) {
	if strings.TrimSpace(text) == "" {
		return 0, false, false
	}
	fold := normalizeFold(text)
	comp := compactText(text)
	if comp == "" {
		return 0, false, false
	}

	// 若查询指定了明确季数（如 "权力的游戏 第八季"），优先做剧名+季数/合集判定
	if plan.Season != nil {
		baseHit := false
		for _, bc := range plan.Season.baseCompacts {
			if bc != "" && strings.Contains(comp, bc) {
				baseHit = true
				break
			}
		}
		if baseHit {
			// A. 精准命中目标单季（第八季 / 第8季 / S08 / S8 / Season 8）
			if matchesSingleSeason(fold, comp, plan.Season) {
				return 98, true, false
			}
			// B. 兼容命中包含目标季数的多季合集包（1-8季 / S01-S08 / 全8季 / 全季）
			if matchesSeasonCollection(fold, comp, plan.Season.season) {
				return 89, true, false
			}
			// C. 检查是否明确标了其他冲突单季（如第一季 / S01）
			if hasOtherExplicitSeason(fold, plan.Season.season) {
				return 48, true, true
			}
		}
	}

	// 检查主词
	if ok, exact := matchTermInText(text, plan.Primary, fold, comp, isTitle); ok {
		if !isTitle {
			return 50, true, false
		}
		if isEmbeddedInOtherCJKWord(fold, plan.Primary.fold) {
			return 78, true, false
		}
		if exact {
			return 108, true, false
		}
		return plan.Primary.baseScore, true, false
	}

	// 检查改写词（续集/季数/主副标题）
	for _, v := range plan.Variants {
		if ok, exact := matchTermInText(text, v, fold, comp, isTitle); ok {
			if !isTitle {
				return 49, true, false
			}
			if isEmbeddedInOtherCJKWord(fold, v.fold) {
				return 78, true, false
			}
			s := v.baseScore
			if exact && s < 102 {
				s += 3
			}
			return s, true, false
		}
	}

	// 检查别名（注意：能走到这里说明主词、改写词及排在前面的中文别名均未命中）
	queryHasHan := containsHan(plan.Primary.raw)
	for _, al := range plan.Aliases {
		if ok, exact := matchTermInText(text, al, fold, comp, isTitle); ok {
			if !isTitle {
				// 若用户搜的是中文片名，而简介里仅命中外文别名且标题自带另一部冲突中文片名，同样不纳入
				if queryHasHan && !containsHan(al.raw) && hasConflictingLeadingChineseTitle(text, fold, al) {
					continue
				}
				return 48, true, false
			}
			// 核心防串台护栏：用户搜中文片名（如「冷藏」）时，若资源未命中任何中文主词/中文译名，
			// 仅靠外文别名（如 Cold Storage）命中，但资源标题开头却明确写着另一部不同的中文片名（如「绿液惊魂 Cold Storage (2026)」），
			// 说明这是英文撞名的另一部电影，直接拦截不作为命中！
			if queryHasHan && !containsHan(al.raw) && hasConflictingLeadingChineseTitle(text, fold, al) {
				continue
			}
			if isEmbeddedInOtherCJKWord(fold, al.fold) {
				return 76, true, false
			}
			s := al.baseScore
			if exact && s < 98 {
				s += 3
			}
			return s, true, false
		}
	}

	return 0, false, false
}

func matchTermInText(rawText string, mt matchTerm, textFold, textCompact string, isTitle bool) (matched bool, exact bool) {
	if mt.compact == "" {
		return false, false
	}
	if mt.isShortASC {
		if !containsASCIIWord(textFold, mt.fold) {
			return false, false
		}
		return true, textCompact == mt.compact
	}
	if !strings.Contains(textCompact, mt.compact) {
		return false, false
	}
	if !isTitle {
		return true, false
	}
	if textCompact == mt.compact {
		return true, true
	}
	if isCoreTitleExactMatch(rawText, textFold, textCompact, mt) {
		return true, true
	}
	return true, false
}

// isCoreTitleExactMatch 判断关键词是否为资源标题的核心主片名（兼容「[电影] 冷藏 (2026)」「《冷藏》」「[冷藏/全家就弑你家]」等常见网盘命名格式）。
func isCoreTitleExactMatch(rawText, textFold, textCompact string, mt matchTerm) bool {
	// 1. 剥离年份与通用修饰前缀后位于标题首部，且紧跟年份或非汉字/非字母边界
	trimmedComp := stripBenignLeadingCompact(textCompact)
	if strings.HasPrefix(trimmedComp, mt.compact) {
		rest := strings.TrimPrefix(trimmedComp, mt.compact)
		if rest == "" || (len(rest) >= 4 && rest[0] >= '0' && rest[0] <= '9') {
			return true
		}
	}

	// 2. 在折叠文本中出现且紧邻左右均为书名号/方括号/空格/分隔符（且不被其他汉字包裹）
	if mt.fold != "" {
		if idx := strings.Index(textFold, mt.fold); idx >= 0 {
			before := textFold[:idx]
			after := textFold[idx+len(mt.fold):]

			leftClean := isCleanTitleLeftBoundary(before)
			rightClean := isCleanTitleRightBoundary(after)
			if leftClean && rightClean && !isEmbeddedInOtherCJKWord(textFold, mt.fold) {
				return true
			}
		}
	}
	_ = rawText
	return false
}

func stripBenignLeadingCompact(comp string) string {
	s := comp
	changed := true
	for changed && len(s) > 0 {
		changed = false
		if len(s) > 4 && (strings.HasPrefix(s, "19") || strings.HasPrefix(s, "20")) &&
			isASCIIDigit(s[2]) && isASCIIDigit(s[3]) {
			s = s[4:]
			changed = true
			continue
		}
		for _, pfx := range benignTitlePrefixes {
			if strings.HasPrefix(s, pfx) && len(s) > len(pfx) {
				s = s[len(pfx):]
				changed = true
				break
			}
		}
	}
	return s
}

func isCleanTitleLeftBoundary(before string) bool {
	t := strings.TrimSpace(before)
	if t == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(t)
	switch r {
	case '[', ']', '【', '】', '《', '「', '『', '(', '（', ':', '：', '·', '|', '丨', '/':
		// 仅在左侧前缀不超过 24 个字符（例如 "[电影] "、"2026日本恐怖电影《"）时视为主片名位置
		return utf8.RuneCountInString(t) <= 24
	}
	return false
}

func isCleanTitleRightBoundary(after string) bool {
	t := strings.TrimSpace(after)
	if t == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(t)
	if r >= '0' && r <= '9' {
		return true
	}
	switch r {
	case ')', '）', ']', '】', '》', '」', '』', '(', '（', '[', '【', '/', '|', '丨', '-', '—', ':', '：', ',', '，', '.':
		return true
	}
	// 如「《冷藏 チルド》」或「无人生还 And Then There Were None」：中文主名后紧跟空格与外文原名
	if len(after) > 0 && (after[0] == ' ' || after[0] == '\t') && !unicode.Is(unicode.Han, r) {
		return true
	}
	return false
}

// hasConflictingLeadingChineseTitle 检测外文别名命中前是否带有另一部截然不同的中文专有片名（例如搜「冷藏」却遇到「绿液惊魂 Cold Storage (2026)」）。
func hasConflictingLeadingChineseTitle(rawTitle, textFold string, al matchTerm) bool {
	anchorPos := locateForeignAliasPos(textFold, al.fold)
	if anchorPos <= 0 {
		return false
	}
	prefix := textFold[:anchorPos]
	if !containsHan(prefix) {
		return false
	}

	// 1. 先剔除开头的字幕组/压制组/资源站标签（如【幻月字幕组】、[人人影视]）
	cleaned := reLeadingFansubTag.ReplaceAllString(prefix, " ")

	// 2. 提取所有汉字并剥离通用影视/地区/类型修饰词（如「高清」「日本」「恐怖」「电影」）
	var hanBuf strings.Builder
	for _, r := range cleaned {
		if unicode.Is(unicode.Han, r) {
			hanBuf.WriteRune(r)
		} else {
			hanBuf.WriteByte(' ')
		}
	}
	rem := reGenericPrefixHan.ReplaceAllString(hanBuf.String(), "")
	rem = strings.TrimSpace(strings.ReplaceAll(rem, " ", ""))

	// 若剥离通用修饰词后仍残留 >=2 个连续汉字（如「绿液惊魂」），判定为另一部冲突中文片名
	return utf8.RuneCountInString(rem) >= 2
}

func locateForeignAliasPos(textFold, aliasFold string) int {
	if aliasFold == "" {
		return -1
	}
	if pos := strings.Index(textFold, aliasFold); pos >= 0 {
		return pos
	}
	// 兼容点号/下划线分隔的英文发布名（如 "绿液惊魂.Cold.Storage.2026" 匹配 "cold storage"）
	var firstWord strings.Builder
	for i := 0; i < len(aliasFold); i++ {
		if isASCIIAlphaNum(aliasFold[i]) {
			firstWord.WriteByte(aliasFold[i])
		} else if firstWord.Len() > 0 {
			break
		}
	}
	w := firstWord.String()
	if len(w) >= 2 {
		start := 0
		for {
			idx := strings.Index(textFold[start:], w)
			if idx < 0 {
				break
			}
			pos := start + idx
			end := pos + len(w)
			leftOK := pos == 0 || !isASCIIAlphaNum(textFold[pos-1])
			rightOK := end == len(textFold) || !isASCIIAlphaNum(textFold[end])
			if leftOK && rightOK {
				return pos
			}
			start = pos + 1
		}
	}
	return -1
}

// isEmbeddedInOtherCJKWord 检测中文关键词是否被包裹在另一个更长的专有名词中（如搜 "无人生还" 遇到 "京师无人生还"）。
func isEmbeddedInOtherCJKWord(textFold, termFold string) bool {
	termFold = strings.TrimSpace(termFold)
	if termFold == "" || !containsHan(termFold) {
		return false
	}
	idx := strings.Index(textFold, termFold)
	if idx < 0 {
		return false
	}

	before := textFold[:idx]
	after := textFold[idx+len(termFold):]

	// 检查紧邻左侧是否为连续汉字（且不是 "电影"/"新版" 等通用修饰前缀）
	if r, size := utf8.DecodeLastRuneInString(before); size > 0 && unicode.Is(unicode.Han, r) {
		cjkLeft := trailingHanChunk(before)
		if !hasAnySuffix(cjkLeft, benignTitlePrefixes) {
			return true
		}
	}
	// 检查紧邻右侧是否为连续汉字（且不是 "全集"/"合集"/"原盘" 等通用后缀）
	if r, size := utf8.DecodeRuneInString(after); size > 0 && unicode.Is(unicode.Han, r) {
		cjkRight := leadingHanChunk(after)
		if !hasAnyPrefix(cjkRight, benignTitleSuffixes) {
			return true
		}
	}
	return false
}

func trailingHanChunk(s string) string {
	runes := []rune(s)
	i := len(runes)
	for i > 0 && unicode.Is(unicode.Han, runes[i-1]) {
		i--
	}
	return string(runes[i:])
}

func leadingHanChunk(s string) string {
	runes := []rune(s)
	i := 0
	for i < len(runes) && unicode.Is(unicode.Han, runes[i]) {
		i++
	}
	return string(runes[:i])
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suf := range suffixes {
		if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func containsASCIIWord(textFold, word string) bool {
	if word == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(textFold[start:], word)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(word)
		leftOK := pos == 0 || !isASCIIAlphaNum(textFold[pos-1])
		rightOK := end == len(textFold) || !isASCIIAlphaNum(textFold[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func qualityBonus(res store.Resource) int {
	bonus := 0
	tagSet := make(map[string]bool, len(res.QualityTags))
	for _, t := range res.QualityTags {
		tagSet[t] = true
	}
	if tagSet["4K"] {
		bonus += 8
	} else if tagSet["1080P"] {
		bonus += 5
	} else if tagSet["720P"] {
		bonus += 2
	}
	if tagSet["REMUX"] || tagSet["原盘"] {
		bonus += 7
	}
	if tagSet["杜比视界"] || tagSet["HDR"] {
		bonus += 5
	}
	if tagSet["杜比全景声"] {
		bonus += 2
	}
	if tagSet["中字"] {
		bonus += 4
	}
	if tagSet["全集"] {
		bonus += 3
	}
	if res.Passcode != "" || res.DriveType == "aliyun" || res.DriveType == "magnet" {
		bonus += 2
	}
	if res.FileSizeBytes > 0 {
		bonus += 1
	}
	return bonus
}

func hasNonVideoIntent(kw string, aliases []string) bool {
	lower := strings.ToLower(kw)
	for _, tk := range nonVideoIntentTokens {
		if strings.Contains(lower, tk) {
			return true
		}
	}
	for _, al := range aliases {
		alLower := strings.ToLower(al)
		for _, tk := range nonVideoIntentTokens {
			if strings.Contains(alLower, tk) {
				return true
			}
		}
	}
	return false
}

func isNonVideoResource(title, desc string) bool {
	tLower := strings.ToLower(title)
	for _, tk := range nonVideoResourceTokens {
		if strings.Contains(tLower, tk) {
			return true
		}
	}
	// 若标题已具备明确的影视画质/封装特征，则不因长简介里的频道口号误判
	for _, vk := range videoSignalTokens {
		if strings.Contains(tLower, vk) {
			return false
		}
	}
	dLower := strings.ToLower(desc)
	for _, tk := range nonVideoResourceTokens {
		if strings.Contains(dLower, tk) {
			return true
		}
	}
	return false
}

func parseSeasonQuery(kw string) (base string, season int, ok bool) {
	if m := reSeasonCN.FindStringSubmatch(kw); len(m) >= 3 {
		b := strings.TrimSpace(m[1])
		n := parseChineseOrArabicInt(m[2])
		if b != "" && n >= 1 && n <= 50 {
			return b, n, true
		}
	}
	if m := reSeasonEN.FindStringSubmatch(kw); len(m) >= 4 {
		b := strings.TrimSpace(m[1])
		numStr := m[2]
		if numStr == "" {
			numStr = m[3]
		}
		n, _ := strconv.Atoi(numStr)
		if b != "" && n >= 1 && n <= 50 {
			return b, n, true
		}
	}
	return "", 0, false
}

func buildSingleSeasonTokens(season int) []string {
	out := []string{
		"第" + strconv.Itoa(season) + "季",
		"season" + strconv.Itoa(season),
	}
	if cn := intToChineseNum(season); cn != "" {
		out = append(out, "第"+cn+"季")
	}
	return out
}

func matchesSingleSeason(textFold, textCompact string, spec *seasonSpec) bool {
	for _, tk := range spec.singleMatches {
		if strings.Contains(textCompact, tk) {
			return true
		}
	}
	sPad := strconv.Itoa(spec.season)
	if spec.season < 10 {
		sPad = "0" + sPad
	}
	if containsSeasonCode(textFold, "s"+sPad) || containsSeasonCode(textFold, "s"+strconv.Itoa(spec.season)) {
		return true
	}
	return false
}

func containsSeasonCode(textFold, code string) bool {
	start := 0
	for {
		idx := strings.Index(textFold[start:], code)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(code)
		leftOK := pos == 0 || !isASCIIAlphaNum(textFold[pos-1])
		// 右侧允许紧跟 e01 / ep01（如 s08e01），但不允许紧跟其他数字（防止 s1 误命中 s10）
		rightOK := end == len(textFold) || (!isASCIIDigit(textFold[end]) && (textFold[end] == 'e' || !isASCIIAlphaNum(textFold[end])))
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func matchesSeasonCollection(textFold, textCompact string, targetSeason int) bool {
	for _, m := range reRangeCN.FindAllStringSubmatch(textFold, -1) {
		if len(m) >= 3 {
			st := parseChineseOrArabicInt(m[1])
			ed := parseChineseOrArabicInt(m[2])
			if st > 0 && ed >= st && targetSeason >= st && targetSeason <= ed {
				return true
			}
		}
	}
	for _, m := range reRangeS.FindAllStringSubmatch(textFold, -1) {
		if len(m) >= 3 {
			st, _ := strconv.Atoi(m[1])
			ed, _ := strconv.Atoi(m[2])
			if st > 0 && ed >= st && targetSeason >= st && targetSeason <= ed {
				return true
			}
		}
	}
	for _, m := range reTotalCN.FindAllStringSubmatch(textFold, -1) {
		if len(m) >= 2 {
			tot := parseChineseOrArabicInt(m[1])
			if tot >= targetSeason {
				return true
			}
		}
	}
	if strings.Contains(textCompact, "全季") && !hasOtherExplicitSeason(textFold, targetSeason) {
		return true
	}
	return false
}

func hasOtherExplicitSeason(textFold string, targetSeason int) bool {
	matches := reAnySingle.FindAllStringSubmatch(textFold, -1)
	foundOther := false
	for _, m := range matches {
		var n int
		if m[1] != "" {
			n = parseChineseOrArabicInt(m[1])
		} else if m[2] != "" {
			n, _ = strconv.Atoi(m[2])
		}
		if n > 0 {
			if n == targetSeason {
				return false
			}
			foundOther = true
		}
	}
	return foundOther
}

func makeMatchTerm(raw string, baseScore int) matchTerm {
	fold := normalizeFold(raw)
	comp := compactText(raw)
	shortASC := false
	if len(comp) > 0 && len(comp) <= 3 && !containsHan(comp) {
		shortASC = true
	}
	return matchTerm{
		raw:        raw,
		fold:       fold,
		compact:    comp,
		baseScore:  baseScore,
		isShortASC: shortASC,
	}
}

func normalizeFold(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		// 全角 ASCII 转半角
		if r == '\u3000' {
			r = ' '
		} else if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		r = unicode.ToLower(r)
		if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func compactText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		r = unicode.ToLower(r)
		if unicode.Is(unicode.Han, r) || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseChineseOrArabicInt(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	cnDigit := map[rune]int{
		'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
		'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	runes := []rune(s)
	if len(runes) == 1 {
		if runes[0] == '十' {
			return 10
		}
		return cnDigit[runes[0]]
	}
	if len(runes) == 2 && runes[0] == '十' {
		return 10 + cnDigit[runes[1]]
	}
	if len(runes) == 2 && runes[1] == '十' {
		return cnDigit[runes[0]] * 10
	}
	if len(runes) == 3 && runes[1] == '十' {
		return cnDigit[runes[0]]*10 + cnDigit[runes[2]]
	}
	return 0
}

func intToChineseNum(n int) string {
	digits := []string{"", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	switch {
	case n >= 1 && n <= 9:
		return digits[n]
	case n == 10:
		return "十"
	case n > 10 && n < 20:
		return "十" + digits[n%10]
	case n >= 20 && n < 100:
		tens := digits[n/10] + "十"
		if n%10 == 0 {
			return tens
		}
		return tens + digits[n%10]
	default:
		return ""
	}
}

func intToRoman(n int) string {
	romans := []string{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X"}
	if n >= 1 && n < len(romans) {
		return romans[n]
	}
	return ""
}

func romanToInt(s string) int {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "II":
		return 2
	case "III":
		return 3
	case "IV":
		return 4
	case "V":
		return 5
	case "VI":
		return 6
	case "VII":
		return 7
	case "VIII":
		return 8
	case "IX":
		return 9
	case "X":
		return 10
	default:
		return 0
	}
}

func appendUniqueStr(slice []string, val string) []string {
	for _, s := range slice {
		if s == val {
			return slice
		}
	}
	return append(slice, val)
}
