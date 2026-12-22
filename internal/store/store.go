package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type cacheEntry struct {
	payload   []byte
	expiresAt int64
}

type Store struct {
	writeDB *sql.DB
	readDB  *sql.DB

	settingsMu sync.Mutex
	settings   atomic.Value // AppSettings

	l1Mu    sync.RWMutex
	l1Cache map[string]cacheEntry

	savedMu  sync.RWMutex
	savedSet map[string]struct{}
}

func Open(dataDir string, defaultSettings AppSettings) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dbPath := filepath.Join(dataDir, "reelpan.db")
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=cache_size(-32000)&_pragma=temp_store(MEMORY)"

	writeDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	readDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	readDB.SetMaxOpenConns(8)
	readDB.SetMaxIdleConns(8)

	s := &Store{
		writeDB:  writeDB,
		readDB:   readDB,
		l1Cache:  make(map[string]cacheEntry, 256),
		savedSet: make(map[string]struct{}, 64),
	}
	if err := s.migrate(); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.loadOrInitSettings(defaultSettings); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.reloadSavedSet(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	var errs []error
	if s.readDB != nil {
		if err := s.readDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.writeDB != nil {
		if err := s.writeDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS http_cache (
	cache_key TEXT PRIMARY KEY,
	payload BLOB NOT NULL,
	expires_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_http_cache_expires ON http_cache(expires_at);

CREATE TABLE IF NOT EXISTS resources (
	id TEXT PRIMARY KEY,
	canonical_key TEXT NOT NULL UNIQUE,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	drive_type TEXT NOT NULL,
	share_url TEXT NOT NULL,
	passcode TEXT NOT NULL DEFAULT '',
	file_size_bytes INTEGER NOT NULL DEFAULT 0,
	size_label TEXT NOT NULL DEFAULT '',
	quality_tags_json TEXT NOT NULL DEFAULT '[]',
	source TEXT NOT NULL DEFAULT '',
	poster_url TEXT NOT NULL DEFAULT '',
	check_status TEXT NOT NULL DEFAULT 'unchecked',
	check_summary TEXT NOT NULL DEFAULT '',
	checked_at INTEGER NOT NULL DEFAULT 0,
	file_tree_json TEXT NOT NULL DEFAULT '',
	published_at TEXT NOT NULL DEFAULT '',
	clicks INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_resources_updated ON resources(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_resources_drive ON resources(drive_type);

CREATE TABLE IF NOT EXISTS watchlist (
	media_id TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'douban',
	media_type TEXT NOT NULL DEFAULT 'movie',
	title TEXT NOT NULL,
	original_title TEXT NOT NULL DEFAULT '',
	aliases_json TEXT NOT NULL DEFAULT '[]',
	year TEXT NOT NULL DEFAULT '',
	rating REAL NOT NULL DEFAULT 0,
	poster_url TEXT NOT NULL DEFAULT '',
	subtitle TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'want',
	note TEXT NOT NULL DEFAULT '',
	watched_at TEXT NOT NULL DEFAULT '',
	personal_rating REAL NOT NULL DEFAULT 0,
	genres_json TEXT NOT NULL DEFAULT '[]',
	regions_json TEXT NOT NULL DEFAULT '[]',
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (source, media_id)
);
CREATE INDEX IF NOT EXISTS idx_watchlist_updated ON watchlist(updated_at DESC);

CREATE TABLE IF NOT EXISTS saved_resources (
	resource_id TEXT PRIMARY KEY,
	tags_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_saved_updated ON saved_resources(updated_at DESC);

CREATE TABLE IF NOT EXISTS search_history (
	keyword_norm TEXT PRIMARY KEY,
	keyword TEXT NOT NULL,
	count INTEGER NOT NULL DEFAULT 1,
	last_result_count INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_history_updated ON search_history(updated_at DESC);

CREATE TABLE IF NOT EXISTS wish_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wish_updated ON wish_requests(updated_at DESC);
`
	if _, err := s.writeDB.Exec(schema); err != nil {
		return err
	}
	return s.ensureWatchlistColumns()
}

func (s *Store) ensureWatchlistColumns() error {
	rows, err := s.writeDB.Query(`PRAGMA table_info(watchlist)`)
	if err != nil {
		return err
	}
	existing := make(map[string]bool, 16)
	for rows.Next() {
		var (
			cid        int
			name, ctyp string
			notNull    int
			dflt       sql.NullString
			pk         int
		)
		if rows.Scan(&cid, &name, &ctyp, &notNull, &dflt, &pk) == nil {
			existing[strings.ToLower(name)] = true
		}
	}
	_ = rows.Close()

	addCols := []struct {
		name string
		ddl  string
	}{
		{"watched_at", `ALTER TABLE watchlist ADD COLUMN watched_at TEXT NOT NULL DEFAULT ''`},
		{"personal_rating", `ALTER TABLE watchlist ADD COLUMN personal_rating REAL NOT NULL DEFAULT 0`},
		{"genres_json", `ALTER TABLE watchlist ADD COLUMN genres_json TEXT NOT NULL DEFAULT '[]'`},
		{"regions_json", `ALTER TABLE watchlist ADD COLUMN regions_json TEXT NOT NULL DEFAULT '[]'`},
	}
	for _, col := range addCols {
		if !existing[col.name] {
			if _, err := s.writeDB.Exec(col.ddl); err != nil {
				return err
			}
		}
	}

	// 兼容旧数据：为升级前已标记「已看」但尚无 watched_at 的条目回填观影日期
	_, _ = s.writeDB.Exec(`
		UPDATE watchlist
		SET watched_at = strftime('%Y-%m-%d', updated_at, 'unixepoch', 'localtime')
		WHERE status = 'watched' AND watched_at = '' AND updated_at > 0
	`)
	_, _ = s.writeDB.Exec(`CREATE INDEX IF NOT EXISTS idx_watchlist_status_watched ON watchlist(status, watched_at DESC, updated_at DESC)`)
	return nil
}

func (s *Store) loadOrInitSettings(def AppSettings) error {
	var raw string
	err := s.readDB.QueryRow(`SELECT value_json FROM settings WHERE key = 'app'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s.SaveSettings(def)
	}
	if err != nil {
		return err
	}
	var loaded AppSettings
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return s.SaveSettings(def)
	}
	loaded = normalizeSettings(loaded, def)
	s.settings.Store(loaded)
	return nil
}

func normalizeSettings(cfg AppSettings, def AppSettings) AppSettings {
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)
	if cfg.SearchConcurrency <= 0 || cfg.SearchConcurrency > 64 {
		cfg.SearchConcurrency = def.SearchConcurrency
	}
	if cfg.ChannelTimeoutSec <= 0 || cfg.ChannelTimeoutSec > 30 {
		cfg.ChannelTimeoutSec = def.ChannelTimeoutSec
	}
	if len(cfg.TelegramChannels) == 0 {
		cfg.TelegramChannels = def.TelegramChannels
	} else {
		seen := make(map[string]bool, len(cfg.TelegramChannels))
		clean := make([]TelegramChannel, 0, len(cfg.TelegramChannels))
		for _, ch := range cfg.TelegramChannels {
			id := NormalizeChannelID(ch.ID)
			if id == "" || seen[strings.ToLower(id)] {
				continue
			}
			seen[strings.ToLower(id)] = true
			name := strings.TrimSpace(ch.Name)
			if name == "" {
				name = "@" + id
			}
			clean = append(clean, TelegramChannel{ID: id, Name: name, Enabled: ch.Enabled})
		}
		if len(clean) == 0 {
			clean = def.TelegramChannels
		}
		cfg.TelegramChannels = clean
	}
	cfg.ExternalPanSou.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.ExternalPanSou.BaseURL), "/")
	cfg.CustomWebhook.Name = strings.TrimSpace(cfg.CustomWebhook.Name)
	cfg.CustomWebhook.URLTemplate = strings.TrimSpace(cfg.CustomWebhook.URLTemplate)
	return cfg
}

// NormalizeChannelID 支持输入 @channel、https://t.me/s/channel 或 https://t.me/channel/12345 自动提取纯频道名。
func NormalizeChannelID(raw string) string {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"https://t.me/s/", "http://t.me/s/", "https://t.me/", "http://t.me/", "https://telegram.me/s/", "https://telegram.me/"} {
		if strings.HasPrefix(strings.ToLower(s), prefix) {
			s = s[len(prefix):]
			break
		}
	}
	s = strings.TrimPrefix(s, "@")
	if idx := strings.IndexAny(s, "/?# "); idx >= 0 {
		s = s[:idx]
	}
	if len(s) < 3 || len(s) > 64 {
		return ""
	}
	for _, ch := range s {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return ""
		}
	}
	return s
}

func (s *Store) GetSettings() AppSettings {
	v := s.settings.Load().(AppSettings)
	out := v
	out.TelegramChannels = append([]TelegramChannel(nil), v.TelegramChannels...)
	return out
}

func (s *Store) SaveSettings(cfg AppSettings) error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()

	def := DefaultSettings("", true)
	cfg = normalizeSettings(cfg, def)
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	_, err = s.writeDB.Exec(
		`INSERT INTO settings(key, value_json, updated_at) VALUES('app', ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		string(data), now,
	)
	if err != nil {
		return err
	}
	s.settings.Store(cfg)
	// 修改代理或搜索源配置后，立即清理搜索缓存快照，防止此前断网留下的“0 条结果”锁死 15 分钟
	_ = s.DeleteCachePrefix("search:")
	return nil
}

// --- L1 + SQLite 双层缓存 ---

func (s *Store) GetCache(key string) ([]byte, bool) {
	now := time.Now().Unix()
	s.l1Mu.RLock()
	ent, ok := s.l1Cache[key]
	s.l1Mu.RUnlock()
	if ok {
		if ent.expiresAt > now {
			cp := make([]byte, len(ent.payload))
			copy(cp, ent.payload)
			return cp, true
		}
		s.l1Mu.Lock()
		delete(s.l1Cache, key)
		s.l1Mu.Unlock()
	}

	var payload []byte
	var expiresAt int64
	err := s.readDB.QueryRow(`SELECT payload, expires_at FROM http_cache WHERE cache_key = ?`, key).Scan(&payload, &expiresAt)
	if err != nil || expiresAt <= now {
		return nil, false
	}
	s.putL1(key, payload, expiresAt)
	cp := make([]byte, len(payload))
	copy(cp, payload)
	return cp, true
}

func (s *Store) SetCache(key string, payload []byte, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	now := time.Now().Unix()
	exp := time.Now().Add(ttl).Unix()
	cp := make([]byte, len(payload))
	copy(cp, payload)
	s.putL1(key, cp, exp)
	_, err := s.writeDB.Exec(
		`INSERT INTO http_cache(cache_key, payload, expires_at, updated_at) VALUES(?, ?, ?, ?)
		 ON CONFLICT(cache_key) DO UPDATE SET payload = excluded.payload, expires_at = excluded.expires_at, updated_at = excluded.updated_at`,
		key, cp, exp, now,
	)
	return err
}

func (s *Store) putL1(key string, payload []byte, expiresAt int64) {
	s.l1Mu.Lock()
	if len(s.l1Cache) >= 1024 {
		// 轻量驱逐已过期或最前项，避免内存无限增长
		now := time.Now().Unix()
		removed := 0
		for k, v := range s.l1Cache {
			if v.expiresAt <= now || removed < 128 {
				delete(s.l1Cache, k)
				removed++
				if removed >= 128 {
					break
				}
			}
		}
	}
	s.l1Cache[key] = cacheEntry{payload: payload, expiresAt: expiresAt}
	s.l1Mu.Unlock()
}

func (s *Store) DeleteCachePrefix(prefix string) error {
	s.l1Mu.Lock()
	for k := range s.l1Cache {
		if strings.HasPrefix(k, prefix) {
			delete(s.l1Cache, k)
		}
	}
	s.l1Mu.Unlock()
	_, err := s.writeDB.Exec(`DELETE FROM http_cache WHERE cache_key LIKE ?`, prefix+"%")
	return err
}

func (s *Store) ClearAllCache() error {
	s.l1Mu.Lock()
	s.l1Cache = make(map[string]cacheEntry, 128)
	s.l1Mu.Unlock()
	_, err := s.writeDB.Exec(`DELETE FROM http_cache`)
	return err
}

// --- 资源归档、查询与相关推荐 ---

func (s *Store) UpsertResourcesBatch(items []Resource) ([]Resource, error) {
	if len(items) == 0 {
		return nil, nil
	}
	now := time.Now().Unix()
	tx, err := s.writeDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
		INSERT INTO resources(
			id, canonical_key, title, description, drive_type, share_url, passcode,
			file_size_bytes, size_label, quality_tags_json, source, poster_url,
			check_status, check_summary, checked_at, published_at, updated_at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(canonical_key) DO UPDATE SET
			title = CASE WHEN length(excluded.title) >= length(resources.title) THEN excluded.title ELSE resources.title END,
			description = CASE WHEN excluded.description != '' THEN excluded.description ELSE resources.description END,
			share_url = excluded.share_url,
			passcode = CASE WHEN excluded.passcode != '' THEN excluded.passcode ELSE resources.passcode END,
			file_size_bytes = CASE WHEN excluded.file_size_bytes > 0 THEN excluded.file_size_bytes ELSE resources.file_size_bytes END,
			size_label = CASE WHEN excluded.size_label != '' THEN excluded.size_label ELSE resources.size_label END,
			quality_tags_json = CASE WHEN excluded.quality_tags_json != '[]' THEN excluded.quality_tags_json ELSE resources.quality_tags_json END,
			source = CASE WHEN excluded.source != '' THEN excluded.source ELSE resources.source END,
			poster_url = CASE WHEN excluded.poster_url != '' THEN excluded.poster_url ELSE resources.poster_url END,
			published_at = CASE WHEN excluded.published_at != '' THEN excluded.published_at ELSE resources.published_at END,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	out := make([]Resource, 0, len(items))
	for _, r := range items {
		if r.CanonicalKey == "" || !IsSafeShareURL(r.ShareURL) {
			continue
		}
		if r.ID == "" {
			r.ID = ResourceIDFromCanonical(r.CanonicalKey)
		}
		r.PosterURL = StripImageProxyURL(r.PosterURL)
		if r.CheckStatus == "" {
			r.CheckStatus = "unchecked"
		}
		tagsJSON, _ := json.Marshal(r.QualityTags)
		if len(r.QualityTags) == 0 {
			tagsJSON = []byte("[]")
		}
		if _, err := stmt.Exec(
			r.ID, r.CanonicalKey, r.Title, r.Description, r.DriveType, r.ShareURL, r.Passcode,
			r.FileSizeBytes, r.SizeLabel, string(tagsJSON), r.Source, r.PosterURL,
			r.CheckStatus, r.CheckSummary, r.CheckedAt, r.PublishedAt, now,
		); err != nil {
			return nil, err
		}
		r.DriveLabel = DriveLabel(r.DriveType)
		r.SourceDisplay = FriendlySourceLabel(r.Source)
		r.Saved = s.IsResourceSaved(r.ID)
		r.UpdatedAt = now
		out = append(out, r)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// 回填数据库中已持久化的验链状态与点击数，确保实时搜索不会覆盖已有验链绿标
	s.hydrateCheckStates(out)
	return out, nil
}

func (s *Store) hydrateCheckStates(items []Resource) {
	if len(items) == 0 {
		return
	}
	placeholders := strings.Repeat("?,", len(items))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(items))
	idxByID := make(map[string]int, len(items))
	for i := range items {
		args[i] = items[i].ID
		idxByID[items[i].ID] = i
	}
	rows, err := s.readDB.Query(
		`SELECT id, passcode, check_status, check_summary, checked_at, clicks FROM resources WHERE id IN (`+placeholders+`)`,
		args...,
	)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, pass, status, summary string
		var checkedAt, clicks int64
		if err := rows.Scan(&id, &pass, &status, &summary, &checkedAt, &clicks); err == nil {
			if idx, ok := idxByID[id]; ok {
				if items[idx].Passcode == "" && pass != "" {
					items[idx].Passcode = pass
				}
				if status != "" && status != "unchecked" {
					items[idx].CheckStatus = status
					items[idx].CheckSummary = summary
					items[idx].CheckedAt = checkedAt
				}
				items[idx].Clicks = clicks
			}
		}
	}
}

func (s *Store) GetResource(id string) (*Resource, error) {
	row := s.readDB.QueryRow(`
		SELECT id, canonical_key, title, description, drive_type, share_url, passcode,
		       file_size_bytes, size_label, quality_tags_json, source, poster_url,
		       check_status, check_summary, checked_at, file_tree_json, published_at, clicks, updated_at
		FROM resources WHERE id = ?`, id)
	r, err := scanResource(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	r.Saved = s.IsResourceSaved(r.ID)
	return &r, nil
}

func (s *Store) IncrementResourceClick(id string) {
	_, _ = s.writeDB.Exec(`UPDATE resources SET clicks = clicks + 1 WHERE id = ?`, id)
}

func (s *Store) UpdateResourceCheck(id, status, summary, passcode string, checkedAt int64) error {
	if strings.TrimSpace(passcode) != "" {
		_, err := s.writeDB.Exec(
			`UPDATE resources SET check_status = ?, check_summary = ?, passcode = ?, checked_at = ? WHERE id = ?`,
			status, summary, strings.TrimSpace(passcode), checkedAt, id,
		)
		return err
	}
	_, err := s.writeDB.Exec(
		`UPDATE resources SET check_status = ?, check_summary = ?, checked_at = ? WHERE id = ?`,
		status, summary, checkedAt, id,
	)
	return err
}

func (s *Store) UpdateResourceFileTree(id string, nodes []FileNode) error {
	raw, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_, err = s.writeDB.Exec(`UPDATE resources SET file_tree_json = ? WHERE id = ?`, string(raw), id)
	return err
}

// SearchLocalResources 本地归档快速检索（用于 SSE 首包 <15ms 预推送及详情页相关推荐）。
func (s *Store) SearchLocalResources(keywords []string, excludeID string, limit int) ([]Resource, error) {
	if limit <= 0 {
		limit = 20
	}
	cleanKws := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		t := strings.TrimSpace(kw)
		if len([]rune(t)) >= 2 {
			cleanKws = append(cleanKws, t)
		}
	}
	if len(cleanKws) == 0 {
		return nil, nil
	}
	clauses := make([]string, 0, len(cleanKws))
	args := make([]any, 0, len(cleanKws)*2+2)
	for _, kw := range cleanKws {
		clauses = append(clauses, `(title LIKE ? OR description LIKE ?)`)
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	query := `
		SELECT id, canonical_key, title, description, drive_type, share_url, passcode,
		       file_size_bytes, size_label, quality_tags_json, source, poster_url,
		       check_status, check_summary, checked_at, file_tree_json, published_at, clicks, updated_at
		FROM resources
		WHERE (` + strings.Join(clauses, " OR ") + `)`
	if excludeID != "" {
		query += ` AND id != ?`
		args = append(args, excludeID)
	}
	query += ` ORDER BY CASE WHEN check_status = 'ok' THEN 0 WHEN check_status = 'bad' THEN 2 ELSE 1 END, updated_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.readDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Resource
	for rows.Next() {
		r, err := scanResource(rows)
		if err == nil && r.CheckStatus != "bad" {
			r.Saved = s.IsResourceSaved(r.ID)
			out = append(out, r)
		}
	}
	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanResource(sc rowScanner) (Resource, error) {
	var r Resource
	var tagsRaw, treeRaw string
	err := sc.Scan(
		&r.ID, &r.CanonicalKey, &r.Title, &r.Description, &r.DriveType, &r.ShareURL, &r.Passcode,
		&r.FileSizeBytes, &r.SizeLabel, &tagsRaw, &r.Source, &r.PosterURL,
		&r.CheckStatus, &r.CheckSummary, &r.CheckedAt, &treeRaw, &r.PublishedAt, &r.Clicks, &r.UpdatedAt,
	)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(tagsRaw), &r.QualityTags)
	if r.QualityTags == nil {
		r.QualityTags = []string{}
	}
	if strings.TrimSpace(treeRaw) != "" {
		r.FileTree = json.RawMessage(treeRaw)
	}
	r.DriveLabel = DriveLabel(r.DriveType)
	r.SourceDisplay = FriendlySourceLabel(r.Source)
	r.PosterURL = StripImageProxyURL(r.PosterURL)
	return r, nil
}

// --- 个人片单 (Watchlist) ---

func normalizeWatchedDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 10 {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func (s *Store) UpsertWatchlist(item WatchlistItem) (WatchlistItem, error) {
	item.MediaID = strings.TrimSpace(item.MediaID)
	item.Title = strings.TrimSpace(item.Title)
	if item.MediaID == "" || item.Title == "" {
		return item, errors.New("影视编号与标题不能为空")
	}
	if item.Source == "" {
		item.Source = "douban"
	}
	if item.MediaType == "" {
		item.MediaType = "movie"
	}
	switch item.Status {
	case "want", "watching", "watched":
	default:
		item.Status = "want"
	}
	if item.PersonalRating < 0 {
		item.PersonalRating = 0
	} else if item.PersonalRating > 5 {
		item.PersonalRating = 5
	}

	item.WatchedAt = normalizeWatchedDate(item.WatchedAt)
	if item.Status == "watched" && item.WatchedAt == "" {
		var prevDate string
		_ = s.readDB.QueryRow(`SELECT watched_at FROM watchlist WHERE source = ? AND media_id = ?`, item.Source, item.MediaID).Scan(&prevDate)
		prevDate = normalizeWatchedDate(prevDate)
		if prevDate != "" {
			item.WatchedAt = prevDate
		} else {
			item.WatchedAt = time.Now().Format("2006-01-02")
		}
	}

	item.PosterURL = StripImageProxyURL(item.PosterURL)
	item.UpdatedAt = time.Now().Unix()
	item.Genres = normalizeTags(item.Genres)
	item.Regions = normalizeTags(item.Regions)

	aliasesJSON, _ := json.Marshal(item.Aliases)
	if len(item.Aliases) == 0 {
		aliasesJSON = []byte("[]")
	}
	genresJSON, _ := json.Marshal(item.Genres)
	if len(item.Genres) == 0 {
		genresJSON = []byte("[]")
	}
	regionsJSON, _ := json.Marshal(item.Regions)
	if len(item.Regions) == 0 {
		regionsJSON = []byte("[]")
	}

	_, err := s.writeDB.Exec(`
		INSERT INTO watchlist(media_id, source, media_type, title, original_title, aliases_json, year, rating, poster_url, subtitle, status, note, watched_at, personal_rating, genres_json, regions_json, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source, media_id) DO UPDATE SET
			media_type = CASE WHEN excluded.media_type != '' THEN excluded.media_type ELSE watchlist.media_type END,
			title = excluded.title,
			original_title = CASE WHEN excluded.original_title != '' THEN excluded.original_title ELSE watchlist.original_title END,
			aliases_json = CASE WHEN excluded.aliases_json != '[]' THEN excluded.aliases_json ELSE watchlist.aliases_json END,
			year = CASE WHEN excluded.year != '' THEN excluded.year ELSE watchlist.year END,
			rating = CASE WHEN excluded.rating > 0 THEN excluded.rating ELSE watchlist.rating END,
			poster_url = CASE WHEN excluded.poster_url != '' THEN excluded.poster_url ELSE watchlist.poster_url END,
			subtitle = CASE WHEN excluded.subtitle != '' THEN excluded.subtitle ELSE watchlist.subtitle END,
			status = excluded.status,
			note = excluded.note,
			watched_at = CASE WHEN excluded.watched_at != '' THEN excluded.watched_at ELSE watchlist.watched_at END,
			personal_rating = excluded.personal_rating,
			genres_json = CASE WHEN excluded.genres_json != '[]' THEN excluded.genres_json ELSE watchlist.genres_json END,
			regions_json = CASE WHEN excluded.regions_json != '[]' THEN excluded.regions_json ELSE watchlist.regions_json END,
			updated_at = excluded.updated_at
	`, item.MediaID, item.Source, item.MediaType, item.Title, item.OriginalTitle, string(aliasesJSON),
		item.Year, item.Rating, item.PosterURL, item.Subtitle, item.Status, item.Note,
		item.WatchedAt, item.PersonalRating, string(genresJSON), string(regionsJSON), item.UpdatedAt)
	return item, err
}

func (s *Store) ListWatchlist(status string) ([]WatchlistItem, error) {
	query := `SELECT media_id, source, media_type, title, original_title, aliases_json, year, rating, poster_url, subtitle, status, note, watched_at, personal_rating, genres_json, regions_json, updated_at FROM watchlist`
	var args []any
	if status != "" && status != "all" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	if status == "watched" {
		query += ` ORDER BY CASE WHEN watched_at != '' THEN watched_at ELSE strftime('%Y-%m-%d', updated_at, 'unixepoch', 'localtime') END DESC, updated_at DESC`
	} else {
		query += ` ORDER BY updated_at DESC`
	}
	rows, err := s.readDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WatchlistItem{}
	for rows.Next() {
		var it WatchlistItem
		var aliasesRaw, genresRaw, regionsRaw string
		if err := rows.Scan(&it.MediaID, &it.Source, &it.MediaType, &it.Title, &it.OriginalTitle, &aliasesRaw,
			&it.Year, &it.Rating, &it.PosterURL, &it.Subtitle, &it.Status, &it.Note,
			&it.WatchedAt, &it.PersonalRating, &genresRaw, &regionsRaw, &it.UpdatedAt); err == nil {
			_ = json.Unmarshal([]byte(aliasesRaw), &it.Aliases)
			_ = json.Unmarshal([]byte(genresRaw), &it.Genres)
			_ = json.Unmarshal([]byte(regionsRaw), &it.Regions)
			it.PosterURL = StripImageProxyURL(it.PosterURL)
			out = append(out, it)
		}
	}
	return out, nil
}

func (s *Store) GetWatchlistItem(source, mediaID string) (*WatchlistItem, error) {
	if source == "" {
		source = "douban"
	}
	var it WatchlistItem
	var aliasesRaw, genresRaw, regionsRaw string
	err := s.readDB.QueryRow(
		`SELECT media_id, source, media_type, title, original_title, aliases_json, year, rating, poster_url, subtitle, status, note, watched_at, personal_rating, genres_json, regions_json, updated_at
		 FROM watchlist WHERE source = ? AND media_id = ?`, source, mediaID,
	).Scan(&it.MediaID, &it.Source, &it.MediaType, &it.Title, &it.OriginalTitle, &aliasesRaw,
		&it.Year, &it.Rating, &it.PosterURL, &it.Subtitle, &it.Status, &it.Note,
		&it.WatchedAt, &it.PersonalRating, &genresRaw, &regionsRaw, &it.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(aliasesRaw), &it.Aliases)
	_ = json.Unmarshal([]byte(genresRaw), &it.Genres)
	_ = json.Unmarshal([]byte(regionsRaw), &it.Regions)
	it.PosterURL = StripImageProxyURL(it.PosterURL)
	return &it, nil
}

func (s *Store) DeleteWatchlist(source, mediaID string) error {
	if source == "" {
		source = "douban"
	}
	_, err := s.writeDB.Exec(`DELETE FROM watchlist WHERE source = ? AND media_id = ?`, source, mediaID)
	return err
}

// --- 收藏资源 (Saved Resources) ---

func (s *Store) reloadSavedSet() error {
	rows, err := s.readDB.Query(`SELECT resource_id FROM saved_resources`)
	if err != nil {
		return err
	}
	defer rows.Close()
	set := make(map[string]struct{}, 64)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			set[id] = struct{}{}
		}
	}
	s.savedMu.Lock()
	s.savedSet = set
	s.savedMu.Unlock()
	return nil
}

func (s *Store) IsResourceSaved(id string) bool {
	s.savedMu.RLock()
	_, ok := s.savedSet[id]
	s.savedMu.RUnlock()
	return ok
}

func (s *Store) SaveResource(resourceID string, tags []string, note string) (SavedResource, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return SavedResource{}, errors.New("资源 ID 不能为空")
	}
	cleanTags := normalizeTags(tags)
	tagsJSON, _ := json.Marshal(cleanTags)
	now := time.Now().Unix()
	_, err := s.writeDB.Exec(`
		INSERT INTO saved_resources(resource_id, tags_json, note, updated_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(resource_id) DO UPDATE SET tags_json = excluded.tags_json, note = excluded.note, updated_at = excluded.updated_at
	`, resourceID, string(tagsJSON), strings.TrimSpace(note), now)
	if err != nil {
		return SavedResource{}, err
	}
	s.savedMu.Lock()
	s.savedSet[resourceID] = struct{}{}
	s.savedMu.Unlock()
	res, _ := s.GetResource(resourceID)
	return SavedResource{
		ResourceID: resourceID,
		Resource:   res,
		Tags:       cleanTags,
		Note:       strings.TrimSpace(note),
		UpdatedAt:  now,
	}, nil
}

func (s *Store) GetSavedResource(resourceID string) (*SavedResource, error) {
	var sr SavedResource
	var tagsRaw string
	err := s.readDB.QueryRow(`SELECT resource_id, tags_json, note, updated_at FROM saved_resources WHERE resource_id = ?`, resourceID).
		Scan(&sr.ResourceID, &tagsRaw, &sr.Note, &sr.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(tagsRaw), &sr.Tags)
	if sr.Tags == nil {
		sr.Tags = []string{}
	}
	return &sr, nil
}

func (s *Store) RemoveSavedResource(resourceID string) error {
	_, err := s.writeDB.Exec(`DELETE FROM saved_resources WHERE resource_id = ?`, resourceID)
	if err == nil {
		s.savedMu.Lock()
		delete(s.savedSet, resourceID)
		s.savedMu.Unlock()
	}
	return err
}

func (s *Store) ListSavedResources() ([]SavedResource, error) {
	rows, err := s.readDB.Query(`
		SELECT sr.resource_id, sr.tags_json, sr.note, sr.updated_at
		FROM saved_resources sr
		ORDER BY sr.updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SavedResource{}
	for rows.Next() {
		var sr SavedResource
		var tagsRaw string
		if err := rows.Scan(&sr.ResourceID, &tagsRaw, &sr.Note, &sr.UpdatedAt); err == nil {
			_ = json.Unmarshal([]byte(tagsRaw), &sr.Tags)
			if sr.Tags == nil {
				sr.Tags = []string{}
			}
			if res, _ := s.GetResource(sr.ResourceID); res != nil {
				sr.Resource = res
			}
			out = append(out, sr)
		}
	}
	return out, nil
}

func normalizeTags(tags []string) []string {
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" || len([]rune(trimmed)) > 24 {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
		if len(out) >= 15 {
			break
		}
	}
	return out
}

// --- 搜索历史与热搜榜 ---

func (s *Store) RecordSearch(keyword string, resultCount int) error {
	kw := strings.TrimSpace(keyword)
	if kw == "" || len([]rune(kw)) > 100 {
		return nil
	}
	norm := strings.ToLower(kw)
	now := time.Now().Unix()
	_, err := s.writeDB.Exec(`
		INSERT INTO search_history(keyword_norm, keyword, count, last_result_count, updated_at)
		VALUES(?, ?, 1, ?, ?)
		ON CONFLICT(keyword_norm) DO UPDATE SET
			keyword = excluded.keyword,
			count = search_history.count + 1,
			last_result_count = CASE WHEN excluded.last_result_count > 0 THEN excluded.last_result_count ELSE search_history.last_result_count END,
			updated_at = excluded.updated_at
	`, norm, kw, resultCount, now)
	return err
}

func (s *Store) ListSearchHistory(limit int) ([]SearchHistoryItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.readDB.Query(`SELECT keyword, count, last_result_count, updated_at FROM search_history ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchHistoryItem{}
	for rows.Next() {
		var it SearchHistoryItem
		if err := rows.Scan(&it.Keyword, &it.Count, &it.LastResultCount, &it.UpdatedAt); err == nil {
			out = append(out, it)
		}
	}
	return out, nil
}

func (s *Store) HotKeywords(window string, limit int) ([]SearchHistoryItem, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	query := `SELECT keyword, count, last_result_count, updated_at FROM search_history`
	var args []any
	if window == "24h" {
		query += ` WHERE updated_at >= ?`
		args = append(args, time.Now().Add(-24*time.Hour).Unix())
	}
	query += ` ORDER BY count DESC, updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.readDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchHistoryItem{}
	for rows.Next() {
		var it SearchHistoryItem
		if err := rows.Scan(&it.Keyword, &it.Count, &it.LastResultCount, &it.UpdatedAt); err == nil {
			out = append(out, it)
		}
	}
	return out, nil
}

func (s *Store) SuggestLocalHistory(prefix string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 6
	}
	norm := strings.ToLower(strings.TrimSpace(prefix))
	var rows *sql.Rows
	var err error
	if norm == "" {
		rows, err = s.readDB.Query(`SELECT keyword FROM search_history ORDER BY updated_at DESC LIMIT ?`, limit)
	} else {
		rows, err = s.readDB.Query(`SELECT keyword FROM search_history WHERE keyword_norm LIKE ? ORDER BY count DESC, updated_at DESC LIMIT ?`, "%"+norm+"%", limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var kw string
		if err := rows.Scan(&kw); err == nil {
			out = append(out, kw)
		}
	}
	return out, nil
}

func (s *Store) DeleteSearchHistory(keyword string, clearAll bool) error {
	if clearAll {
		_, err := s.writeDB.Exec(`DELETE FROM search_history`)
		return err
	}
	norm := strings.ToLower(strings.TrimSpace(keyword))
	if norm == "" {
		return errors.New("删除单条搜索记录时必须提供关键词")
	}
	_, err := s.writeDB.Exec(`DELETE FROM search_history WHERE keyword_norm = ?`, norm)
	return err
}

// --- 求片清单 (Wish List) ---

func (s *Store) CreateWish(title, note string) (WishItem, error) {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 120 {
		return WishItem{}, errors.New("求片名称不能为空且不超过 120 字")
	}
	now := time.Now().Unix()
	res, err := s.writeDB.Exec(
		`INSERT INTO wish_requests(title, note, status, created_at, updated_at) VALUES(?, ?, 'pending', ?, ?)`,
		title, strings.TrimSpace(note), now, now,
	)
	if err != nil {
		return WishItem{}, err
	}
	id, _ := res.LastInsertId()
	return WishItem{ID: id, Title: title, Note: strings.TrimSpace(note), Status: "pending", CreatedAt: now, UpdatedAt: now}, nil
}

func (s *Store) UpdateWishStatus(id int64, status string) error {
	if status != "pending" && status != "found" {
		return errors.New("无效的状态值")
	}
	_, err := s.writeDB.Exec(`UPDATE wish_requests SET status = ?, updated_at = ? WHERE id = ?`, status, time.Now().Unix(), id)
	return err
}

func (s *Store) DeleteWish(id int64) error {
	_, err := s.writeDB.Exec(`DELETE FROM wish_requests WHERE id = ?`, id)
	return err
}

func (s *Store) ListWishes() ([]WishItem, error) {
	rows, err := s.readDB.Query(`SELECT id, title, note, status, created_at, updated_at FROM wish_requests ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WishItem{}
	for rows.Next() {
		var w WishItem
		if err := rows.Scan(&w.ID, &w.Title, &w.Note, &w.Status, &w.CreatedAt, &w.UpdatedAt); err == nil {
			out = append(out, w)
		}
	}
	return out, nil
}

// --- 备份导出与安全防误清导入 ---

func (s *Store) ExportBackup() (BackupBundle, error) {
	wl, err := s.ListWatchlist("all")
	if err != nil {
		return BackupBundle{}, err
	}
	sr, err := s.ListSavedResources()
	if err != nil {
		return BackupBundle{}, err
	}
	wishes, err := s.ListWishes()
	if err != nil {
		return BackupBundle{}, err
	}
	hist, err := s.ListSearchHistory(100)
	if err != nil {
		return BackupBundle{}, err
	}
	return BackupBundle{
		App:            "reelpan",
		Version:        1,
		ExportedAt:     time.Now().Unix(),
		Watchlist:      wl,
		SavedResources: sr,
		WishRequests:   wishes,
		SearchHistory:  hist,
	}, nil
}

// ImportBackup 严格校验备份 JSON 结构（拒绝空对象、package.json 或无任何合法集合字段的外部 JSON），防止 replace=true 误清用户数据。
func (s *Store) ImportBackup(rawJSON []byte, replace bool) (map[string]int, error) {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(rawJSON, &rawMap); err != nil {
		return nil, errors.New("备份文件不是有效的 JSON 对象")
	}
	_, hasWL := rawMap["watchlist"]
	_, hasSR := rawMap["saved_resources"]
	_, hasWish := rawMap["wish_requests"]
	_, hasHist := rawMap["search_history"]
	if !hasWL && !hasSR && !hasWish && !hasHist {
		return nil, errors.New("备份文件缺少有效的片单或收藏字段，已阻止导入以保护现有数据")
	}

	var bundle BackupBundle
	if err := json.Unmarshal(rawJSON, &bundle); err != nil {
		return nil, errors.New("备份文件字段结构不匹配：" + err.Error())
	}
	if bundle.Version != 0 && bundle.Version != 1 {
		return nil, fmt.Errorf("不支持的备份版本号：%d", bundle.Version)
	}
	if replace && len(bundle.Watchlist) == 0 && len(bundle.SavedResources) == 0 && len(bundle.WishRequests) == 0 && len(bundle.SearchHistory) == 0 {
		if bundle.App != "reelpan" {
			return nil, errors.New("检测到空外部 JSON，已拒绝覆盖清空现有数据")
		}
	}

	tx, err := s.writeDB.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if replace {
		for _, tbl := range []string{"watchlist", "saved_resources", "wish_requests", "search_history"} {
			if _, err := tx.Exec(`DELETE FROM ` + tbl); err != nil {
				return nil, err
			}
		}
	}

	counts := map[string]int{"watchlist": 0, "saved_resources": 0, "wish_requests": 0, "search_history": 0}
	now := time.Now().Unix()

	for _, it := range bundle.Watchlist {
		if strings.TrimSpace(it.MediaID) == "" || strings.TrimSpace(it.Title) == "" {
			continue
		}
		if it.Source == "" {
			it.Source = "douban"
		}
		if it.MediaType == "" {
			it.MediaType = "movie"
		}
		if it.Status != "want" && it.Status != "watching" && it.Status != "watched" {
			it.Status = "want"
		}
		if it.UpdatedAt <= 0 {
			it.UpdatedAt = now
		}
		watchedAt := normalizeWatchedDate(it.WatchedAt)
		if it.Status == "watched" && watchedAt == "" {
			watchedAt = time.Unix(it.UpdatedAt, 0).Format("2006-01-02")
		}
		pr := it.PersonalRating
		if pr < 0 {
			pr = 0
		} else if pr > 5 {
			pr = 5
		}
		aliasesJSON, _ := json.Marshal(it.Aliases)
		if len(it.Aliases) == 0 {
			aliasesJSON = []byte("[]")
		}
		genresJSON, _ := json.Marshal(normalizeTags(it.Genres))
		if len(it.Genres) == 0 {
			genresJSON = []byte("[]")
		}
		regionsJSON, _ := json.Marshal(normalizeTags(it.Regions))
		if len(it.Regions) == 0 {
			regionsJSON = []byte("[]")
		}
		if _, err := tx.Exec(`
			INSERT INTO watchlist(media_id, source, media_type, title, original_title, aliases_json, year, rating, poster_url, subtitle, status, note, watched_at, personal_rating, genres_json, regions_json, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(source, media_id) DO UPDATE SET
				title=excluded.title, status=excluded.status, note=excluded.note, poster_url=excluded.poster_url,
				watched_at=CASE WHEN excluded.watched_at != '' THEN excluded.watched_at ELSE watchlist.watched_at END,
				personal_rating=excluded.personal_rating,
				genres_json=CASE WHEN excluded.genres_json != '[]' THEN excluded.genres_json ELSE watchlist.genres_json END,
				regions_json=CASE WHEN excluded.regions_json != '[]' THEN excluded.regions_json ELSE watchlist.regions_json END,
				updated_at=excluded.updated_at
		`, it.MediaID, it.Source, it.MediaType, it.Title, it.OriginalTitle, string(aliasesJSON),
			it.Year, it.Rating, StripImageProxyURL(it.PosterURL), it.Subtitle, it.Status, it.Note,
			watchedAt, pr, string(genresJSON), string(regionsJSON), it.UpdatedAt); err == nil {
			counts["watchlist"]++
		}
	}

	for _, sr := range bundle.SavedResources {
		if strings.TrimSpace(sr.ResourceID) == "" {
			continue
		}
		if sr.Resource != nil && sr.Resource.CanonicalKey != "" && IsSafeShareURL(sr.Resource.ShareURL) {
			r := sr.Resource
			tagsJSON, _ := json.Marshal(r.QualityTags)
			if len(r.QualityTags) == 0 {
				tagsJSON = []byte("[]")
			}
			_, _ = tx.Exec(`
				INSERT INTO resources(id, canonical_key, title, description, drive_type, share_url, passcode, file_size_bytes, size_label, quality_tags_json, source, poster_url, check_status, check_summary, checked_at, published_at, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(canonical_key) DO NOTHING
			`, sr.ResourceID, r.CanonicalKey, r.Title, r.Description, r.DriveType, r.ShareURL, r.Passcode,
				r.FileSizeBytes, r.SizeLabel, string(tagsJSON), r.Source, StripImageProxyURL(r.PosterURL),
				"unchecked", "", 0, r.PublishedAt, now)
		}
		tagsJSON, _ := json.Marshal(normalizeTags(sr.Tags))
		ts := sr.UpdatedAt
		if ts <= 0 {
			ts = now
		}
		if _, err := tx.Exec(`
			INSERT INTO saved_resources(resource_id, tags_json, note, updated_at) VALUES(?, ?, ?, ?)
			ON CONFLICT(resource_id) DO UPDATE SET tags_json=excluded.tags_json, note=excluded.note, updated_at=excluded.updated_at
		`, sr.ResourceID, string(tagsJSON), sr.Note, ts); err == nil {
			counts["saved_resources"]++
		}
	}

	existingWish := make(map[string]bool)
	if !replace {
		rows, err := tx.Query(`SELECT lower(title) FROM wish_requests`)
		if err == nil {
			for rows.Next() {
				var t string
				if rows.Scan(&t) == nil {
					existingWish[t] = true
				}
			}
			rows.Close()
		}
	}
	for _, w := range bundle.WishRequests {
		t := strings.TrimSpace(w.Title)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if existingWish[key] {
			continue
		}
		existingWish[key] = true
		st := w.Status
		if st != "pending" && st != "found" {
			st = "pending"
		}
		ca := w.CreatedAt
		if ca <= 0 {
			ca = now
		}
		if _, err := tx.Exec(`INSERT INTO wish_requests(title, note, status, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
			t, strings.TrimSpace(w.Note), st, ca, now); err == nil {
			counts["wish_requests"]++
		}
	}

	for _, h := range bundle.SearchHistory {
		kw := strings.TrimSpace(h.Keyword)
		if kw == "" {
			continue
		}
		cnt := h.Count
		if cnt <= 0 {
			cnt = 1
		}
		ts := h.UpdatedAt
		if ts <= 0 {
			ts = now
		}
		if _, err := tx.Exec(`
			INSERT INTO search_history(keyword_norm, keyword, count, last_result_count, updated_at) VALUES(?, ?, ?, ?, ?)
			ON CONFLICT(keyword_norm) DO UPDATE SET count = MAX(search_history.count, excluded.count), updated_at = MAX(search_history.updated_at, excluded.updated_at)
		`, strings.ToLower(kw), kw, cnt, h.LastResultCount, ts); err == nil {
			counts["search_history"]++
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	_ = s.reloadSavedSet()
	return counts, nil
}

func (s *Store) Ping(ctx context.Context) error {
	return s.readDB.PingContext(ctx)
}
