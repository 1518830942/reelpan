package checker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1518830942/reelpan/internal/store"
)

const (
	defaultBrowserUA       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"
	maxExpandedRootFolders = 3
)

type treeErrorKind int

const (
	treeErrUnknown treeErrorKind = iota
	treeErrLocked
	treeErrBad
)

type treeFetchStateError struct {
	kind    treeErrorKind
	message string
}

func (e *treeFetchStateError) Error() string {
	return e.message
}

// FetchFileTree 拉取四大主流网盘（百度网盘、夸克网盘、阿里云盘、123云盘）的真实免登文件目录树并持久化入库。
func (c *Checker) FetchFileTree(ctx context.Context, id string, overridePasscode string) (nodes []store.FileNode, message string, supported bool, err error) {
	if c.store == nil {
		return nil, "存储未初始化", false, errors.New("store 未初始化")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "资源编号不能为空", false, errors.New("资源编号不能为空")
	}

	res, err := c.store.GetResource(id)
	if err != nil {
		return nil, "读取资源失败", false, err
	}
	if res == nil {
		return nil, "未找到对应的资源记录", false, errors.New("未找到对应的资源记录")
	}

	drive := strings.ToLower(strings.TrimSpace(res.DriveType))
	passcode := strings.TrimSpace(overridePasscode)
	hasOverride := passcode != ""
	if passcode == "" {
		passcode = strings.TrimSpace(res.Passcode)
	}

	switch drive {
	case "baidu":
		nodes, err = c.fetchBaiduTree(ctx, res.ShareURL, passcode)
	case "quark":
		nodes, err = c.fetchQuarkTree(ctx, res.ShareURL, passcode)
	case "aliyun":
		nodes, err = c.fetchAliyunTree(ctx, res.ShareURL, passcode)
	case "123":
		nodes, err = c.fetch123Tree(ctx, res.ShareURL, passcode)
	default:
		return nil, fmt.Sprintf("%s暂不支持免登录预览文件目录树，请直接打开分享链接查看", store.DriveLabel(drive)), false, nil
	}

	nowSec := time.Now().Unix()
	if err != nil {
		var stErr *treeFetchStateError
		if errors.As(err, &stErr) {
			switch stErr.kind {
			case treeErrLocked:
				_ = c.store.UpdateResourceCheck(res.ID, "locked", stErr.message, "", nowSec)
			case treeErrBad:
				_ = c.store.UpdateResourceCheck(res.ID, "bad", stErr.message, "", nowSec)
			}
			return nil, stErr.message, true, nil
		}
		return nil, "拉取目录列表失败：" + err.Error(), true, err
	}

	sortFileNodes(nodes)
	_ = c.store.UpdateResourceFileTree(res.ID, nodes)

	// 目录树成功拉取即证明链接有效，同步点亮绿标并保存用户补填的正确提取码
	passToSave := ""
	if hasOverride || (res.Passcode == "" && passcode != "") {
		passToSave = passcode
	}
	if len(nodes) > 0 {
		_ = c.store.UpdateResourceCheck(res.ID, "ok", fmt.Sprintf("链接有效（共 %d 项）", len(nodes)), passToSave, nowSec)
	}

	return nodes, fmt.Sprintf("共解析到 %d 个顶层文件/文件夹", len(nodes)), true, nil
}

// --- 1. 百度网盘匿名目录树 ---

type baiduListItem struct {
	ServerFilename string          `json:"server_filename"`
	Path           string          `json:"path"`
	SizeRaw        json.RawMessage `json:"size"`
	IsDirRaw       json.RawMessage `json:"isdir"`
}

func (c *Checker) fetchBaiduTree(ctx context.Context, shareURL, pwd string) ([]store.FileNode, error) {
	shortURL, urlPwd := parseBaiduShortURL(shareURL)
	if shortURL == "" {
		return nil, errors.New("无法解析百度网盘分享标识")
	}
	if pwd == "" {
		pwd = urlPwd
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	referer := "https://pan.baidu.com/s/1" + shortURL
	var bdclnd string

	// 有提取码时先调用 /share/verify 换取 randsk (BDCLND cookie)
	if pwd != "" {
		verifyURL := fmt.Sprintf("https://pan.baidu.com/share/verify?surl=%s&pwd=%s", url.QueryEscape(shortURL), url.QueryEscape(pwd))
		form := url.Values{
			"pwd":       {pwd},
			"vcode":     {""},
			"vcode_str": {""},
		}
		body, _, err := c.doDirectHTTP(reqCtx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()), map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
			"Referer":      referer,
			"Origin":       "https://pan.baidu.com",
		})
		if err != nil {
			return nil, err
		}
		var verifyResp struct {
			Errno  int    `json:"errno"`
			Errmsg string `json:"errmsg"`
			ErrMsg string `json:"err_msg"`
			Randsk string `json:"randsk"`
		}
		if err := json.Unmarshal(body, &verifyResp); err != nil {
			return nil, errors.New("百度网盘校验响应格式异常")
		}
		switch verifyResp.Errno {
		case 0:
			bdclnd = strings.TrimSpace(verifyResp.Randsk)
		case -9, -12, -62:
			return nil, &treeFetchStateError{kind: treeErrLocked, message: "提取码错误或需要输入提取码"}
		case -7, 105, 115, 117, 145:
			return nil, &treeFetchStateError{kind: treeErrBad, message: "该百度网盘分享已失效或被取消"}
		default:
			msg := firstText(verifyResp.Errmsg, verifyResp.ErrMsg, fmt.Sprintf("百度网盘校验异常 (errno=%d)", verifyResp.Errno))
			return nil, errors.New(msg)
		}
	}

	rootItems, err := c.fetchBaiduListDir(reqCtx, shortURL, referer, bdclnd, "", true)
	if err != nil {
		return nil, err
	}

	nodes := make([]store.FileNode, 0, len(rootItems))
	var dirPaths []struct {
		nodeIdx int
		path    string
	}

	for _, it := range rootItems {
		name := strings.TrimSpace(it.ServerFilename)
		if name == "" {
			continue
		}
		isDir := parseFlexBool(it.IsDirRaw)
		size := parseFlexInt64(it.SizeRaw)
		if isDir {
			size = 0
		}
		node := store.FileNode{
			Name:      name,
			IsDir:     isDir,
			Size:      size,
			SizeLabel: formatNodeSize(size, isDir),
		}
		if isDir && strings.TrimSpace(it.Path) != "" && len(dirPaths) < maxExpandedRootFolders {
			dirPaths = append(dirPaths, struct {
				nodeIdx int
				path    string
			}{nodeIdx: len(nodes), path: it.Path})
		}
		nodes = append(nodes, node)
	}

	// 自动展开顶层前几个文件夹的一级子目录
	for _, dp := range dirPaths {
		subItems, subErr := c.fetchBaiduListDir(reqCtx, shortURL, referer, bdclnd, dp.path, false)
		if subErr != nil || len(subItems) == 0 {
			continue
		}
		children := make([]store.FileNode, 0, len(subItems))
		for _, sub := range subItems {
			name := strings.TrimSpace(sub.ServerFilename)
			if name == "" {
				continue
			}
			isDir := parseFlexBool(sub.IsDirRaw)
			sz := parseFlexInt64(sub.SizeRaw)
			if isDir {
				sz = 0
			}
			children = append(children, store.FileNode{
				Name:      name,
				IsDir:     isDir,
				Size:      sz,
				SizeLabel: formatNodeSize(sz, isDir),
			})
		}
		sortFileNodes(children)
		nodes[dp.nodeIdx].Children = children
	}

	return nodes, nil
}

func (c *Checker) fetchBaiduListDir(ctx context.Context, shortURL, referer, bdclnd, dirPath string, isRoot bool) ([]baiduListItem, error) {
	q := url.Values{}
	q.Set("web", "1")
	q.Set("page", "1")
	q.Set("num", "100")
	q.Set("order", "name")
	q.Set("desc", "0")
	q.Set("showempty", "0")
	q.Set("shorturl", shortURL)
	q.Set("clienttype", "0")
	if isRoot {
		q.Set("root", "1")
	} else {
		q.Set("dir", dirPath)
	}

	listURL := "https://pan.baidu.com/share/list?" + q.Encode()
	headers := map[string]string{
		"Accept":  "application/json, text/plain, */*",
		"Referer": referer,
	}
	if bdclnd != "" {
		headers["Cookie"] = "BDCLND=" + bdclnd
	}

	body, _, err := c.doDirectHTTP(ctx, http.MethodGet, listURL, nil, headers)
	if err != nil {
		return nil, err
	}

	var listResp struct {
		Errno  int             `json:"errno"`
		Errmsg string          `json:"errmsg"`
		List   []baiduListItem `json:"list"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return nil, errors.New("百度网盘目录响应格式异常")
	}

	switch listResp.Errno {
	case 0:
		if isRoot && len(listResp.List) == 0 {
			return nil, &treeFetchStateError{kind: treeErrBad, message: "该百度网盘分享内容为空或已失效"}
		}
		return listResp.List, nil
	case -9, -12, -62:
		return nil, &treeFetchStateError{kind: treeErrLocked, message: "该分享需要提取码，请补填提取码后重试"}
	case -7, 105, 115, 117, 145:
		return nil, &treeFetchStateError{kind: treeErrBad, message: "该百度网盘分享链接已失效"}
	default:
		return nil, errors.New(firstText(listResp.Errmsg, fmt.Sprintf("百度网盘返回错误码 %d", listResp.Errno)))
	}
}

// --- 2. 夸克网盘匿名目录树 ---

type quarkDetailItem struct {
	Fid      string          `json:"fid"`
	FileName string          `json:"file_name"`
	SizeRaw  json.RawMessage `json:"size"`
	Dir      *bool           `json:"dir"`
	File     *bool           `json:"file"`
	FileType *int            `json:"file_type"`
}

func (c *Checker) fetchQuarkTree(ctx context.Context, shareURL, passcode string) ([]store.FileNode, error) {
	pwdID, urlPwd := parseQuarkPwdID(shareURL)
	if pwdID == "" {
		return nil, errors.New("无法解析夸克网盘分享标识")
	}
	if passcode == "" {
		passcode = urlPwd
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	tokenPayload, _ := json.Marshal(map[string]any{
		"pwd_id":                            pwdID,
		"passcode":                          passcode,
		"support_visit_limit_private_share": true,
	})
	tokenBody, _, err := c.doDirectHTTP(
		reqCtx,
		http.MethodPost,
		"https://drive-h.quark.cn/1/clouddrive/share/sharepage/token",
		bytes.NewReader(tokenPayload),
		map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json, text/plain, */*",
			"Origin":       "https://pan.quark.cn",
			"Referer":      "https://pan.quark.cn/",
		},
	)
	if err != nil {
		return nil, err
	}

	var tokenResp struct {
		Status  int    `json:"status"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Stoken string `json:"stoken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(tokenBody, &tokenResp); err != nil {
		return nil, errors.New("夸克网盘令牌响应格式异常")
	}

	msgLower := strings.ToLower(tokenResp.Message)
	switch {
	case tokenResp.Code == 41008 || containsAnySub(msgLower, "提取码", "密码", "passcode"):
		return nil, &treeFetchStateError{kind: treeErrLocked, message: firstText(tokenResp.Message, "该夸克分享需要提取码或提取码有误")}
	case tokenResp.Code == 41004 || tokenResp.Code == 41010 || tokenResp.Code == 41011 || containsAnySub(msgLower, "失效", "不存在", "违规", "过期", "取消"):
		return nil, &treeFetchStateError{kind: treeErrBad, message: firstText(tokenResp.Message, "该夸克网盘分享已失效")}
	case tokenResp.Code != 0 || strings.TrimSpace(tokenResp.Data.Stoken) == "":
		return nil, errors.New(firstText(tokenResp.Message, "无法获取夸克网盘分享访问令牌"))
	}

	stoken := strings.TrimSpace(tokenResp.Data.Stoken)
	rootItems, err := c.fetchQuarkDetailDir(reqCtx, pwdID, stoken, "0", true)
	if err != nil {
		return nil, err
	}

	nodes := make([]store.FileNode, 0, len(rootItems))
	var subDirs []struct {
		nodeIdx int
		fid     string
	}

	for _, it := range rootItems {
		name := strings.TrimSpace(it.FileName)
		if name == "" {
			continue
		}
		isDir := isQuarkDir(it)
		sz := parseFlexInt64(it.SizeRaw)
		if isDir {
			sz = 0
		}
		node := store.FileNode{
			Name:      name,
			IsDir:     isDir,
			Size:      sz,
			SizeLabel: formatNodeSize(sz, isDir),
		}
		if isDir && strings.TrimSpace(it.Fid) != "" && len(subDirs) < maxExpandedRootFolders {
			subDirs = append(subDirs, struct {
				nodeIdx int
				fid     string
			}{nodeIdx: len(nodes), fid: it.Fid})
		}
		nodes = append(nodes, node)
	}

	for _, sd := range subDirs {
		subItems, subErr := c.fetchQuarkDetailDir(reqCtx, pwdID, stoken, sd.fid, false)
		if subErr != nil || len(subItems) == 0 {
			continue
		}
		children := make([]store.FileNode, 0, len(subItems))
		for _, sub := range subItems {
			name := strings.TrimSpace(sub.FileName)
			if name == "" {
				continue
			}
			isDir := isQuarkDir(sub)
			sz := parseFlexInt64(sub.SizeRaw)
			if isDir {
				sz = 0
			}
			children = append(children, store.FileNode{
				Name:      name,
				IsDir:     isDir,
				Size:      sz,
				SizeLabel: formatNodeSize(sz, isDir),
			})
		}
		sortFileNodes(children)
		nodes[sd.nodeIdx].Children = children
	}

	return nodes, nil
}

func isQuarkDir(it quarkDetailItem) bool {
	if it.Dir != nil {
		return *it.Dir
	}
	if it.File != nil {
		return !*it.File
	}
	if it.FileType != nil && *it.FileType == 0 {
		return true
	}
	return false
}

func (c *Checker) fetchQuarkDetailDir(ctx context.Context, pwdID, stoken, pdirFid string, isRoot bool) ([]quarkDetailItem, error) {
	q := url.Values{}
	q.Set("pr", "ucpro")
	q.Set("fr", "pc")
	q.Set("pwd_id", pwdID)
	q.Set("stoken", stoken)
	q.Set("pdir_fid", pdirFid)
	q.Set("force", "0")
	q.Set("_page", "1")
	q.Set("_size", "100")
	q.Set("_fetch_banner", "0")
	q.Set("_fetch_share", "0")
	q.Set("_fetch_total", "1")
	q.Set("_sort", "file_type:asc,file_name:asc")

	detailURL := "https://drive-h.quark.cn/1/clouddrive/share/sharepage/detail?" + q.Encode()
	body, _, err := c.doDirectHTTP(ctx, http.MethodGet, detailURL, nil, map[string]string{
		"Accept":  "application/json, text/plain, */*",
		"Origin":  "https://pan.quark.cn",
		"Referer": "https://pan.quark.cn/",
	})
	if err != nil {
		return nil, err
	}

	var detailResp struct {
		Status  int    `json:"status"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			List     []quarkDetailItem `json:"list"`
			IsExpire bool              `json:"is_expire"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &detailResp); err != nil {
		return nil, errors.New("夸克网盘文件列表响应格式异常")
	}

	if detailResp.Code != 0 {
		msgLower := strings.ToLower(detailResp.Message)
		if containsAnySub(msgLower, "提取码", "密码", "passcode") {
			return nil, &treeFetchStateError{kind: treeErrLocked, message: firstText(detailResp.Message, "需要提取码")}
		}
		if containsAnySub(msgLower, "不存在", "失效", "违规", "过期", "取消") {
			return nil, &treeFetchStateError{kind: treeErrBad, message: firstText(detailResp.Message, "分享链接已失效")}
		}
		return nil, errors.New(firstText(detailResp.Message, "获取夸克文件列表失败"))
	}
	if isRoot && len(detailResp.Data.List) == 0 && detailResp.Data.IsExpire {
		return nil, &treeFetchStateError{kind: treeErrBad, message: "该夸克网盘分享已过期"}
	}
	return detailResp.Data.List, nil
}

// --- 3. 阿里云盘匿名目录树 ---

type aliyunFileItem struct {
	FileID  string          `json:"file_id"`
	Name    string          `json:"name"`
	Type    string          `json:"type"`
	SizeRaw json.RawMessage `json:"size"`
}

func (c *Checker) fetchAliyunTree(ctx context.Context, shareURL, sharePwd string) ([]store.FileNode, error) {
	shareID := parseAliyunShareID(shareURL)
	if shareID == "" {
		return nil, errors.New("无法解析阿里云盘分享标识")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	tokenPayload, _ := json.Marshal(map[string]string{
		"share_id":  shareID,
		"share_pwd": sharePwd,
	})
	tokenBody, _, err := c.doDirectHTTP(
		reqCtx,
		http.MethodPost,
		"https://api.aliyundrive.com/v2/share_link/get_share_token",
		bytes.NewReader(tokenPayload),
		map[string]string{
			"Content-Type": "application/json",
			"Origin":       "https://www.alipan.com",
			"Referer":      "https://www.alipan.com/",
			"X-Canary":     "client=web,app=share,version=v2.3.1",
		},
	)
	if err != nil {
		return nil, err
	}

	var tokenResp struct {
		ShareToken string `json:"share_token"`
		Code       string `json:"code"`
		Message    string `json:"message"`
	}
	if err := json.Unmarshal(tokenBody, &tokenResp); err != nil {
		return nil, errors.New("阿里云盘令牌响应格式异常")
	}

	codeLower := strings.ToLower(tokenResp.Code)
	msgLower := strings.ToLower(tokenResp.Message)
	if tokenResp.Code != "" || strings.TrimSpace(tokenResp.ShareToken) == "" {
		switch {
		case containsAnySub(codeLower, "pwd", "password") || containsAnySub(msgLower, "提取码", "密码"):
			return nil, &treeFetchStateError{kind: treeErrLocked, message: firstText(tokenResp.Message, "该阿里云盘分享需要提取码或提取码错误")}
		case containsAnySub(codeLower, "notfound", "cancelled", "canceled", "expired", "forbidden", "sharelink"):
			return nil, &treeFetchStateError{kind: treeErrBad, message: firstText(tokenResp.Message, "该阿里云盘分享已失效或已取消")}
		default:
			return nil, errors.New(firstText(tokenResp.Message, tokenResp.Code, "无法获取阿里云盘访问令牌"))
		}
	}

	shareToken := strings.TrimSpace(tokenResp.ShareToken)
	rootItems, err := c.fetchAliyunShareDir(reqCtx, shareID, shareToken, "root")
	if err != nil {
		return nil, err
	}

	nodes := make([]store.FileNode, 0, len(rootItems))
	var folders []struct {
		nodeIdx int
		fileID  string
	}

	for _, it := range rootItems {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			continue
		}
		isDir := strings.EqualFold(it.Type, "folder") || strings.EqualFold(it.Type, "dir")
		sz := parseFlexInt64(it.SizeRaw)
		if isDir {
			sz = 0
		}
		node := store.FileNode{
			Name:      name,
			IsDir:     isDir,
			Size:      sz,
			SizeLabel: formatNodeSize(sz, isDir),
		}
		if isDir && strings.TrimSpace(it.FileID) != "" && len(folders) < maxExpandedRootFolders {
			folders = append(folders, struct {
				nodeIdx int
				fileID  string
			}{nodeIdx: len(nodes), fileID: it.FileID})
		}
		nodes = append(nodes, node)
	}

	for _, f := range folders {
		subItems, subErr := c.fetchAliyunShareDir(reqCtx, shareID, shareToken, f.fileID)
		if subErr != nil || len(subItems) == 0 {
			continue
		}
		children := make([]store.FileNode, 0, len(subItems))
		for _, sub := range subItems {
			name := strings.TrimSpace(sub.Name)
			if name == "" {
				continue
			}
			isDir := strings.EqualFold(sub.Type, "folder") || strings.EqualFold(sub.Type, "dir")
			sz := parseFlexInt64(sub.SizeRaw)
			if isDir {
				sz = 0
			}
			children = append(children, store.FileNode{
				Name:      name,
				IsDir:     isDir,
				Size:      sz,
				SizeLabel: formatNodeSize(sz, isDir),
			})
		}
		sortFileNodes(children)
		nodes[f.nodeIdx].Children = children
	}

	return nodes, nil
}

func (c *Checker) fetchAliyunShareDir(ctx context.Context, shareID, shareToken, parentFileID string) ([]aliyunFileItem, error) {
	listPayload, _ := json.Marshal(map[string]any{
		"share_id":        shareID,
		"parent_file_id":  parentFileID,
		"limit":           100,
		"order_by":        "name",
		"order_direction": "ASC",
	})
	body, _, err := c.doDirectHTTP(
		ctx,
		http.MethodPost,
		"https://api.aliyundrive.com/adrive/v3/file/list_by_share",
		bytes.NewReader(listPayload),
		map[string]string{
			"Content-Type":  "application/json",
			"x-share-token": shareToken,
			"Origin":        "https://www.alipan.com",
			"Referer":       "https://www.alipan.com/",
			"X-Canary":      "client=web,app=share,version=v2.3.1",
		},
	)
	if err != nil {
		return nil, err
	}

	var listResp struct {
		Items   []aliyunFileItem `json:"items"`
		Code    string           `json:"code"`
		Message string           `json:"message"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return nil, errors.New("阿里云盘目录响应格式异常")
	}
	if listResp.Code != "" {
		codeLower := strings.ToLower(listResp.Code)
		if containsAnySub(codeLower, "notfound", "cancelled", "expired", "forbidden") {
			return nil, &treeFetchStateError{kind: treeErrBad, message: firstText(listResp.Message, "该阿里云盘分享已失效")}
		}
		return nil, errors.New(firstText(listResp.Message, listResp.Code))
	}
	return listResp.Items, nil
}

// --- 4. 123云盘匿名目录树 ---

type pan123InfoItem struct {
	FileID   int64           `json:"FileId"`
	FileName string          `json:"FileName"`
	Type     int             `json:"Type"` // 1 表示文件夹，0 表示文件
	SizeRaw  json.RawMessage `json:"Size"`
}

func (c *Checker) fetch123Tree(ctx context.Context, shareURL, sharePwd string) ([]store.FileNode, error) {
	shareKey := parse123ShareKey(shareURL)
	if shareKey == "" {
		return nil, errors.New("无法解析 123云盘分享标识")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rootItems, err := c.fetch123ShareDir(reqCtx, shareKey, sharePwd, 0)
	if err != nil {
		return nil, err
	}

	nodes := make([]store.FileNode, 0, len(rootItems))
	var folders []struct {
		nodeIdx int
		fileID  int64
	}

	for _, it := range rootItems {
		name := strings.TrimSpace(it.FileName)
		if name == "" {
			continue
		}
		isDir := it.Type == 1
		sz := parseFlexInt64(it.SizeRaw)
		if isDir {
			sz = 0
		}
		node := store.FileNode{
			Name:      name,
			IsDir:     isDir,
			Size:      sz,
			SizeLabel: formatNodeSize(sz, isDir),
		}
		if isDir && it.FileID > 0 && len(folders) < maxExpandedRootFolders {
			folders = append(folders, struct {
				nodeIdx int
				fileID  int64
			}{nodeIdx: len(nodes), fileID: it.FileID})
		}
		nodes = append(nodes, node)
	}

	for _, f := range folders {
		subItems, subErr := c.fetch123ShareDir(reqCtx, shareKey, sharePwd, f.fileID)
		if subErr != nil || len(subItems) == 0 {
			continue
		}
		children := make([]store.FileNode, 0, len(subItems))
		for _, sub := range subItems {
			name := strings.TrimSpace(sub.FileName)
			if name == "" {
				continue
			}
			isDir := sub.Type == 1
			sz := parseFlexInt64(sub.SizeRaw)
			if isDir {
				sz = 0
			}
			children = append(children, store.FileNode{
				Name:      name,
				IsDir:     isDir,
				Size:      sz,
				SizeLabel: formatNodeSize(sz, isDir),
			})
		}
		sortFileNodes(children)
		nodes[f.nodeIdx].Children = children
	}

	return nodes, nil
}

func (c *Checker) fetch123ShareDir(ctx context.Context, shareKey, sharePwd string, parentFileID int64) ([]pan123InfoItem, error) {
	q := url.Values{}
	q.Set("limit", "100")
	q.Set("next", "1")
	q.Set("orderBy", "file_name")
	q.Set("orderDirection", "asc")
	q.Set("shareKey", shareKey)
	q.Set("SharePwd", sharePwd)
	q.Set("ParentFileId", strconv.FormatInt(parentFileID, 10))
	q.Set("Page", "1")

	apiURL := "https://www.123pan.com/b/api/share/get?" + q.Encode()
	body, _, err := c.doDirectHTTP(ctx, http.MethodGet, apiURL, nil, map[string]string{
		"Accept":      "application/json, text/plain, */*",
		"Platform":    "web",
		"App-Version": "3",
		"Origin":      "https://www.123pan.com",
		"Referer":     "https://www.123pan.com/s/" + shareKey,
	})
	if err != nil {
		return nil, err
	}

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			InfoList []pan123InfoItem `json:"InfoList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, errors.New("123云盘目录响应格式异常")
	}

	if resp.Code != 0 {
		msgLower := strings.ToLower(resp.Message)
		switch {
		case containsAnySub(msgLower, "提取码", "密码", "分享码错误", "pwd"):
			return nil, &treeFetchStateError{kind: treeErrLocked, message: firstText(resp.Message, "该 123云盘分享需要提取码或提取码错误")}
		case containsAnySub(msgLower, "失效", "不存在", "过期", "取消", "删除", "违规"):
			return nil, &treeFetchStateError{kind: treeErrBad, message: firstText(resp.Message, "该 123云盘分享链接已失效")}
		default:
			return nil, errors.New(firstText(resp.Message, fmt.Sprintf("123云盘返回错误码 %d", resp.Code)))
		}
	}

	return resp.Data.InfoList, nil
}

// --- 直连请求与分享参数解析辅助函数 ---

func (c *Checker) doDirectHTTP(ctx context.Context, method, targetURL string, body io.Reader, headers map[string]string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckBodyBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func parseBaiduShortURL(rawURL string) (shortURL string, queryPwd string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", ""
	}
	queryPwd = strings.TrimSpace(u.Query().Get("pwd"))
	path := strings.Trim(u.Path, "/")

	var shareID string
	if strings.HasPrefix(path, "s/") {
		shareID = firstSeg(strings.TrimPrefix(path, "s/"))
	} else if strings.HasPrefix(path, "share/init") {
		shareID = strings.TrimSpace(u.Query().Get("surl"))
	}
	if strings.HasPrefix(shareID, "1") && len(shareID) > 1 {
		shortURL = shareID[1:]
	} else {
		shortURL = shareID
	}
	return shortURL, queryPwd
}

func parseQuarkPwdID(rawURL string) (pwdID string, queryPwd string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", ""
	}
	queryPwd = strings.TrimSpace(u.Query().Get("pwd"))
	path := strings.Trim(u.Path, "/")
	if strings.HasPrefix(path, "s/") {
		pwdID = firstSeg(strings.TrimPrefix(path, "s/"))
	}
	return pwdID, queryPwd
}

func parseAliyunShareID(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	if strings.HasPrefix(path, "s/") {
		return firstSeg(strings.TrimPrefix(path, "s/"))
	}
	return firstSeg(path)
}

func parse123ShareKey(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	var key string
	if strings.HasPrefix(path, "s/") {
		key = firstSeg(strings.TrimPrefix(path, "s/"))
	} else {
		key = firstSeg(path)
	}
	key = strings.TrimSuffix(key, ".html")
	key = strings.TrimSuffix(key, ".htm")
	return key
}

func firstSeg(p string) string {
	p = strings.TrimSpace(strings.Trim(p, "/"))
	if idx := strings.IndexByte(p, '/'); idx >= 0 {
		p = p[:idx]
	}
	return p
}

func parseFlexInt64(raw json.RawMessage) int64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return 0
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil && v >= 0 {
		return v
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 {
		return int64(f)
	}
	return 0
}

func parseFlexBool(raw json.RawMessage) bool {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(string(raw)), `"`))
	return s == "1" || s == "true"
}

func formatNodeSize(size int64, isDir bool) string {
	if isDir && size <= 0 {
		return ""
	}
	if size <= 0 {
		return "0 B"
	}
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
		TB = 1024 * GB
	)
	switch {
	case size >= TB:
		return fmt.Sprintf("%.2f TB", float64(size)/float64(TB))
	case size >= GB:
		return fmt.Sprintf("%.2f GB", float64(size)/float64(GB))
	case size >= MB:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(MB))
	case size >= KB:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(KB))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func sortFileNodes(nodes []store.FileNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsDir != nodes[j].IsDir {
			return nodes[i].IsDir
		}
		return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
	})
}

func containsAnySub(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func firstText(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
