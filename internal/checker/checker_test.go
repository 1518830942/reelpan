package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/store"
)

// hostRewriteTransport 将官方网盘 HTTPS 请求透明重定向到本地 httptest.Server，实现 100% 密封无外网单测。
type hostRewriteTransport struct {
	targetURL *url.URL
	base      http.RoundTripper
}

func (rt *hostRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	origHost := clone.URL.Host
	clone.Header.Set("X-Orig-Host", origHost)
	clone.URL.Scheme = rt.targetURL.Scheme
	clone.URL.Host = rt.targetURL.Host
	clone.Host = rt.targetURL.Host
	return rt.base.RoundTrip(clone)
}

func newMockNetdiskServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// 1. 百度网盘：POST /share/verify + GET /share/list
	mux.HandleFunc("/share/verify", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		surl := r.URL.Query().Get("surl")
		pwd := r.FormValue("pwd")
		if pwd == "" {
			pwd = r.URL.Query().Get("pwd")
		}
		w.Header().Set("Content-Type", "application/json")
		if surl == "bdValid01" && pwd == "yu66" {
			_, _ = fmt.Fprint(w, `{"errno":0,"err_msg":"","randsk":"mock_randsk_token_123"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"errno":-9,"errmsg":"提取码错误"}`)
	})

	mux.HandleFunc("/share/list", func(w http.ResponseWriter, r *http.Request) {
		shortURL := r.URL.Query().Get("shorturl")
		cookie := r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "application/json")

		if shortURL == "bdDead99" {
			_, _ = fmt.Fprint(w, `{"errno":117,"errmsg":"分享已过期","list":[]}`)
			return
		}
		if shortURL == "bdValid01" {
			if !strings.Contains(cookie, "BDCLND=mock_randsk_token_123") {
				_, _ = fmt.Fprint(w, `{"errno":-9,"errmsg":"需要提取码","list":[]}`)
				return
			}
			if r.URL.Query().Get("root") == "1" {
				_, _ = fmt.Fprint(w, `{
					"errno": 0,
					"list": [
						{"server_filename": "无人生还 (2015)", "path": "/无人生还 (2015)", "size": 0, "isdir": 1},
						{"server_filename": "海报与花絮.mp4", "path": "/海报与花絮.mp4", "size": 104857600, "isdir": 0}
					]
				}`)
				return
			}
			if r.URL.Query().Get("dir") == "/无人生还 (2015)" {
				_, _ = fmt.Fprint(w, `{
					"errno": 0,
					"list": [
						{"server_filename": "S01E01.1080p.REMUX.mkv", "path": "/无人生还 (2015)/S01E01.1080p.REMUX.mkv", "size": 6442450944, "isdir": "0"}
					]
				}`)
				return
			}
		}
		_, _ = fmt.Fprint(w, `{"errno":-7,"list":[]}`)
	})

	// 2. 夸克网盘：POST /1/clouddrive/share/sharepage/token + GET /1/clouddrive/share/sharepage/detail
	mux.HandleFunc("/1/clouddrive/share/sharepage/token", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PwdID    string `json:"pwd_id"`
			Passcode string `json:"passcode"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if req.PwdID == "qkValid01" {
			if req.Passcode != "qk88" {
				_, _ = fmt.Fprint(w, `{"status":200,"code":41008,"message":"需要提取码"}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"status":200,"code":0,"message":"ok","data":{"stoken":"qk_stoken_abc"}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"status":404,"code":41004,"message":"分享不存在"}`)
	})

	mux.HandleFunc("/1/clouddrive/share/sharepage/detail", func(w http.ResponseWriter, r *http.Request) {
		pwdID := r.URL.Query().Get("pwd_id")
		stoken := r.URL.Query().Get("stoken")
		pdir := r.URL.Query().Get("pdir_fid")
		w.Header().Set("Content-Type", "application/json")
		if pwdID != "qkValid01" || stoken != "qk_stoken_abc" {
			_, _ = fmt.Fprint(w, `{"status":400,"code":41008,"message":"口令无效"}`)
			return
		}
		if pdir == "" || pdir == "0" {
			_, _ = fmt.Fprint(w, `{
				"status": 200,
				"code": 0,
				"data": {
					"share": {"status": 1, "partial_violation": false},
					"list": [
						{"fid": "folder_1", "file_name": "正片4K", "size": 0, "dir": true, "file": false},
						{"fid": "file_1", "file_name": "外挂特效字幕.ass", "size": 524288, "dir": false, "file": true}
					]
				}
			}`)
			return
		}
		if pdir == "folder_1" {
			_, _ = fmt.Fprint(w, `{
				"status": 200,
				"code": 0,
				"data": {
					"list": [
						{"fid": "file_2", "file_name": "无人生还.2160p.HDR.mkv", "size": 21474836480, "dir": false, "file": true}
					]
				}
			}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"status":200,"code":0,"data":{"list":[]}}`)
	})

	// 3. 阿里云盘：匿名验活 + get_share_token + list_by_share
	mux.HandleFunc("/adrive/v3/share_link/get_share_by_anonymous", func(w http.ResponseWriter, r *http.Request) {
		shareID := r.URL.Query().Get("share_id")
		w.Header().Set("Content-Type", "application/json")
		if shareID == "aliValid01" {
			_, _ = fmt.Fprint(w, `{"share_name":"沙丘2 4K收藏版","file_count":2,"share_status":"enabled"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"code":"ShareLink.Cancelled","message":"分享已取消"}`)
	})

	mux.HandleFunc("/v2/share_link/get_share_token", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ShareID  string `json:"share_id"`
			SharePwd string `json:"share_pwd"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if req.ShareID == "aliValid01" {
			_, _ = fmt.Fprint(w, `{"share_token":"ali_share_jwt_token_xyz","expires_in":7200}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"code":"ShareLink.NotFound","message":"分享不存在"}`)
	})

	mux.HandleFunc("/adrive/v3/file/list_by_share", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("x-share-token") != "ali_share_jwt_token_xyz" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"code":"AccessTokenInvalid","message":"缺少 x-share-token"}`)
			return
		}
		var req struct {
			ShareID      string `json:"share_id"`
			ParentFileID string `json:"parent_file_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ParentFileID == "root" {
			_, _ = fmt.Fprint(w, `{
				"items": [
					{"file_id": "ali_dir_1", "name": "Dune.Part.Two.2024", "type": "folder", "size": 0},
					{"file_id": "ali_f_1", "name": "沙丘2.2160p.WEB-DL.mkv", "type": "file", "size": 24696061952}
				]
			}`)
			return
		}
		if req.ParentFileID == "ali_dir_1" {
			_, _ = fmt.Fprint(w, `{
				"items": [
					{"file_id": "ali_f_2", "name": "幕后特辑.1080p.mp4", "type": "file", "size": 1073741824}
				]
			}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"items":[]}`)
	})

	// 4. 123云盘：/api/share/info + /b/api/share/get
	mux.HandleFunc("/api/share/info", func(w http.ResponseWriter, r *http.Request) {
		shareKey := r.URL.Query().Get("shareKey")
		w.Header().Set("Content-Type", "application/json")
		if shareKey == "pbeojv-hT2bh" {
			_, _ = fmt.Fprint(w, `{"code":5103,"message":"需要提取码","data":{"HasPwd":true}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"code":5100,"message":"分享已取消","data":{"HasPwd":false}}`)
	})

	mux.HandleFunc("/b/api/share/get", func(w http.ResponseWriter, r *http.Request) {
		shareKey := r.URL.Query().Get("shareKey")
		sharePwd := r.URL.Query().Get("SharePwd")
		parentID := r.URL.Query().Get("ParentFileId")
		w.Header().Set("Content-Type", "application/json")

		if shareKey != "pbeojv-hT2bh" {
			_, _ = fmt.Fprint(w, `{"code":5100,"message":"分享不存在"}`)
			return
		}
		if sharePwd != "ZY4K" {
			_, _ = fmt.Fprint(w, `{"code":5103,"message":"提取码错误"}`)
			return
		}
		if parentID == "0" || parentID == "" {
			_, _ = fmt.Fprint(w, `{
				"code": 0,
				"message": "ok",
				"data": {
					"InfoList": [
						{"FileId": 7001, "FileName": "特典花絮", "Type": 1, "Size": 0},
						{"FileId": 7002, "FileName": "无人生还.1080p.REMUX.mkv", "Type": 0, "Size": 18790481920}
					]
				}
			}`)
			return
		}
		if parentID == "7001" {
			_, _ = fmt.Fprint(w, `{
				"code": 0,
				"message": "ok",
				"data": {
					"InfoList": [
						{"FileId": 7003, "FileName": "导演访谈.mp4", "Type": 0, "Size": 314572800}
					]
				}
			}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"code":0,"data":{"InfoList":[]}}`)
	})

	// 5. 天翼云盘、UC、115、迅雷验活模拟
	mux.HandleFunc("/api/open/share/getShareInfoByCodeV2.action", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Query().Get("shareCode"), "tyOk01") {
			_, _ = fmt.Fprint(w, `{"shareId":998877,"fileName":"经典老片合集"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"error_code":"ShareNotFound","res_message":"分享链接不存在"}`)
	})

	mux.HandleFunc("/s/ucOk01", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><body>drive.uc.cn 分享文件列表</body></html>`)
	})

	mux.HandleFunc("/webapi/share/snap", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("share_code") == "115Ok01" && r.URL.Query().Get("receive_code") == "p115" {
			_, _ = fmt.Fprint(w, `{"state":true,"errno":0,"data":{"count":1,"share_state":1,"shareinfo":{"share_title":"115原盘","share_state":1}}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"state":false,"errno":4100012,"error":"请输入提取码"}`)
	})

	mux.HandleFunc("/v1/shield/captcha/init", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"captcha_token":"xl_cap_tok"}`)
	})

	mux.HandleFunc("/drive/v1/share", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("share_id") == "xlOk01" {
			_, _ = fmt.Fprint(w, `{"share_status":"OK","share_name":"迅雷4K","file_count":1}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"error":"not found"}`)
	})

	return httptest.NewServer(mux)
}

func newTestChecker(t *testing.T, srv *httptest.Server) (*Checker, *store.Store) {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir, store.DefaultSettings("", false))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	parsedSrv, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse srv url: %v", err)
	}
	mockClient := &http.Client{
		Transport: &hostRewriteTransport{
			targetURL: parsedSrv,
			base:      srv.Client().Transport,
		},
	}

	chk := newWithClient(dataDir, st, nil, mockClient)
	t.Cleanup(func() { _ = chk.Close() })
	return chk, st
}

func TestChecker_CheckResources_LockedOverrideReverifyAndPersistence(t *testing.T) {
	srv := newMockNetdiskServer(t)
	defer srv.Close()

	chk, st := newTestChecker(t, srv)

	seed := []store.Resource{
		{
			CanonicalKey: "baidu:1bdValid01",
			Title:        "无人生还 百度原盘",
			DriveType:    "baidu",
			ShareURL:     "https://pan.baidu.com/s/1bdValid01",
			Passcode:     "", // 初始缺失提取码
		},
		{
			CanonicalKey: "baidu:1bdDead99",
			Title:        "已过期百度分享",
			DriveType:    "baidu",
			ShareURL:     "https://pan.baidu.com/s/1bdDead99",
		},
		{
			CanonicalKey: "quark:qkValid01",
			Title:        "无人生还 夸克4K",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/qkValid01?pwd=qk88",
			Passcode:     "qk88",
		},
		{
			CanonicalKey: "aliyun:aliValid01",
			Title:        "沙丘2 阿里云盘",
			DriveType:    "aliyun",
			ShareURL:     "https://www.alipan.com/s/aliValid01",
		},
		{
			CanonicalKey: "123:pbeojv-hT2bh",
			Title:        "无人生还 123云盘",
			DriveType:    "123",
			ShareURL:     "https://www.123912.com/s/pbeojv-hT2bh",
			Passcode:     "", // 初始缺失提取码
		},
		{
			CanonicalKey: "tianyi:tyOk01",
			Title:        "经典老片 天翼云盘",
			DriveType:    "tianyi",
			ShareURL:     "https://cloud.189.cn/t/tyOk01",
		},
		{
			CanonicalKey: "magnet:abcdef0123456789abcdef0123456789abcdef01",
			Title:        "无人生还 磁力",
			DriveType:    "magnet",
			ShareURL:     "magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01",
		},
	}

	inserted, err := st.UpsertResourcesBatch(seed)
	if err != nil || len(inserted) != len(seed) {
		t.Fatalf("UpsertResourcesBatch failed: len=%d err=%v", len(inserted), err)
	}

	idByKey := map[string]string{}
	ids := make([]string, 0, len(inserted))
	for _, r := range inserted {
		idByKey[r.CanonicalKey] = r.ID
		ids = append(ids, r.ID)
	}

	ctx := context.Background()
	outcomes, err := chk.CheckResources(ctx, ids, "")
	if err != nil {
		t.Fatalf("CheckResources: %v", err)
	}
	if len(outcomes) != len(ids) {
		t.Fatalf("expected %d outcomes, got %d", len(ids), len(outcomes))
	}

	statusByID := map[string]string{}
	for _, o := range outcomes {
		statusByID[o.ResourceID] = o.Status
	}

	wants := map[string]string{
		"baidu:1bdValid01":  "locked",
		"baidu:1bdDead99":   "bad",
		"quark:qkValid01":   "ok",
		"aliyun:aliValid01": "ok",
		"123:pbeojv-hT2bh":  "locked",
		"tianyi:tyOk01":     "ok",
		"magnet:abcdef0123456789abcdef0123456789abcdef01": "unsupported",
	}
	for cKey, wantStatus := range wants {
		id := idByKey[cKey]
		if got := statusByID[id]; got != wantStatus {
			t.Errorf("%s status = %q, want %q", cKey, got, wantStatus)
		}
	}

	// 验证补填 overridePasscode 后，此前 locked 的百度与 123 资源均自动重新验证为 ok 并持久化新提取码！
	bdID := idByKey["baidu:1bdValid01"]
	recheckBD, err := chk.CheckResources(ctx, []string{bdID}, "yu66")
	if err != nil || len(recheckBD) != 1 || recheckBD[0].Status != "ok" {
		t.Fatalf("expected baidu locked->ok after overridePasscode='yu66', got %+v err=%v", recheckBD, err)
	}
	savedBD, _ := st.GetResource(bdID)
	if savedBD == nil || savedBD.CheckStatus != "ok" || savedBD.Passcode != "yu66" {
		t.Fatalf("expected persisted baidu CheckStatus=ok and Passcode=yu66, got %+v", savedBD)
	}

	id123 := idByKey["123:pbeojv-hT2bh"]
	recheck123, err := chk.CheckResources(ctx, []string{id123}, "ZY4K")
	if err != nil || len(recheck123) != 1 || recheck123[0].Status != "ok" {
		t.Fatalf("expected 123 locked->ok after overridePasscode='ZY4K', got %+v err=%v", recheck123, err)
	}
	saved123, _ := st.GetResource(id123)
	if saved123 == nil || saved123.CheckStatus != "ok" || saved123.Passcode != "ZY4K" {
		t.Fatalf("expected persisted 123 CheckStatus=ok and Passcode=ZY4K, got %+v", saved123)
	}
}

func TestChecker_FetchFileTree_FourMainstreamDrivesAndUnsupported(t *testing.T) {
	srv := newMockNetdiskServer(t)
	defer srv.Close()

	chk, st := newTestChecker(t, srv)

	seed := []store.Resource{
		{
			CanonicalKey: "baidu:1bdValid01",
			Title:        "百度目录测试",
			DriveType:    "baidu",
			ShareURL:     "https://pan.baidu.com/s/1bdValid01",
			Passcode:     "yu66",
		},
		{
			CanonicalKey: "quark:qkValid01",
			Title:        "夸克目录测试",
			DriveType:    "quark",
			ShareURL:     "https://pan.quark.cn/s/qkValid01",
			Passcode:     "qk88",
		},
		{
			CanonicalKey: "aliyun:aliValid01",
			Title:        "阿里目录测试",
			DriveType:    "aliyun",
			ShareURL:     "https://www.alipan.com/s/aliValid01",
		},
		{
			CanonicalKey: "123:pbeojv-hT2bh",
			Title:        "123目录测试",
			DriveType:    "123",
			ShareURL:     "https://www.123912.com/s/pbeojv-hT2bh",
			Passcode:     "ZY4K",
		},
		{
			CanonicalKey: "xunlei:xl001",
			Title:        "迅雷不支持目录树测试",
			DriveType:    "xunlei",
			ShareURL:     "https://pan.xunlei.com/s/xl001",
		},
	}

	inserted, err := st.UpsertResourcesBatch(seed)
	if err != nil {
		t.Fatalf("UpsertResourcesBatch: %v", err)
	}
	idByDrive := map[string]string{}
	for _, r := range inserted {
		idByDrive[r.DriveType] = r.ID
	}

	ctx := context.Background()

	// 1. 百度网盘目录树（含文件夹优先排序、子目录展开、大小格式化与持久化）
	bdNodes, msg, supported, err := chk.FetchFileTree(ctx, idByDrive["baidu"], "")
	if err != nil || !supported || len(bdNodes) != 2 {
		t.Fatalf("baidu FetchFileTree failed: supported=%v len=%d msg=%q err=%v", supported, len(bdNodes), msg, err)
	}
	if !bdNodes[0].IsDir || bdNodes[0].Name != "无人生还 (2015)" || len(bdNodes[0].Children) != 1 {
		t.Errorf("unexpected baidu folder node: %+v", bdNodes[0])
	}
	if bdNodes[0].Children[0].SizeLabel != "6.00 GB" {
		t.Errorf("unexpected baidu child SizeLabel: %q", bdNodes[0].Children[0].SizeLabel)
	}
	bdSaved, _ := st.GetResource(idByDrive["baidu"])
	if len(bdSaved.FileTree) == 0 || bdSaved.CheckStatus != "ok" {
		t.Errorf("expected baidu file_tree persisted and check_status=ok, got treeLen=%d status=%s", len(bdSaved.FileTree), bdSaved.CheckStatus)
	}

	// 2. 夸克网盘目录树
	qkNodes, msg, supported, err := chk.FetchFileTree(ctx, idByDrive["quark"], "")
	if err != nil || !supported || len(qkNodes) != 2 {
		t.Fatalf("quark FetchFileTree failed: supported=%v len=%d msg=%q err=%v", supported, len(qkNodes), msg, err)
	}
	if !qkNodes[0].IsDir || qkNodes[0].Name != "正片4K" || len(qkNodes[0].Children) != 1 {
		t.Errorf("unexpected quark folder node: %+v", qkNodes[0])
	}
	if qkNodes[0].Children[0].SizeLabel != "20.00 GB" {
		t.Errorf("unexpected quark child SizeLabel: %q", qkNodes[0].Children[0].SizeLabel)
	}

	// 3. 阿里云盘目录树（校验 x-share-token 链路）
	aliNodes, msg, supported, err := chk.FetchFileTree(ctx, idByDrive["aliyun"], "")
	if err != nil || !supported || len(aliNodes) != 2 {
		t.Fatalf("aliyun FetchFileTree failed: supported=%v len=%d msg=%q err=%v", supported, len(aliNodes), msg, err)
	}
	if !aliNodes[0].IsDir || len(aliNodes[0].Children) != 1 || aliNodes[1].SizeLabel != "23.00 GB" {
		t.Errorf("unexpected aliyun tree nodes: %+v", aliNodes)
	}

	// 4. 123云盘目录树
	p123Nodes, msg, supported, err := chk.FetchFileTree(ctx, idByDrive["123"], "")
	if err != nil || !supported || len(p123Nodes) != 2 {
		t.Fatalf("123 FetchFileTree failed: supported=%v len=%d msg=%q err=%v", supported, len(p123Nodes), msg, err)
	}
	if !p123Nodes[0].IsDir || len(p123Nodes[0].Children) != 1 || p123Nodes[1].SizeLabel != "17.50 GB" {
		t.Errorf("unexpected 123 tree nodes: %+v", p123Nodes)
	}

	// 5. 不支持免登目录树的网盘（迅雷）诚实返回 supported=false 且无 error
	xlNodes, xlMsg, xlSupported, xlErr := chk.FetchFileTree(ctx, idByDrive["xunlei"], "")
	if xlErr != nil || xlSupported || len(xlNodes) != 0 || xlMsg == "" {
		t.Fatalf("expected xunlei supported=false with friendly message, got supported=%v msg=%q err=%v", xlSupported, xlMsg, xlErr)
	}
}

func TestChecker_RemainingDrivesAndForcedDirectClient(t *testing.T) {
	srv := newMockNetdiskServer(t)
	defer srv.Close()

	chk, st := newTestChecker(t, srv)

	seed := []store.Resource{
		{
			CanonicalKey: "uc:ucOk01",
			Title:        "UC 分享测试",
			DriveType:    "uc",
			ShareURL:     "https://drive.uc.cn/s/ucOk01",
		},
		{
			CanonicalKey: "115:115Ok01",
			Title:        "115 分享测试",
			DriveType:    "115",
			ShareURL:     "https://115cdn.com/s/115Ok01?password=p115",
			Passcode:     "p115",
		},
		{
			CanonicalKey: "xunlei:xlOk01",
			Title:        "迅雷分享测试",
			DriveType:    "xunlei",
			ShareURL:     "https://pan.xunlei.com/s/xlOk01?pwd=xlpw",
			Passcode:     "xlpw",
		},
	}
	inserted, err := st.UpsertResourcesBatch(seed)
	if err != nil {
		t.Fatalf("UpsertResourcesBatch: %v", err)
	}
	var ids []string
	for _, r := range inserted {
		ids = append(ids, r.ID)
	}

	outcomes, err := chk.CheckResources(context.Background(), ids, "")
	if err != nil || len(outcomes) != 3 {
		t.Fatalf("CheckResources failed: %+v err=%v", outcomes, err)
	}
	for _, o := range outcomes {
		if o.Status != "ok" {
			t.Errorf("expected resource %s status=ok, got %s (%s)", o.ResourceID, o.Status, o.Summary)
		}
	}

	// 验证生产构造函数 New 即使在 Router 配置了海外代理时，仍强制使用 DirectClient (Proxy == nil)
	router := netrouter.NewRouter("http://127.0.0.1:7897")
	prodChecker := New(t.TempDir(), st, router)
	defer prodChecker.Close()

	if prodChecker.client != router.DirectClient() {
		t.Fatalf("expected Checker to bind strictly to router.DirectClient()")
	}
	tr, ok := prodChecker.client.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatalf("expected DirectClient Transport.Proxy == nil")
	}
}
