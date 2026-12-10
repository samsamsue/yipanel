package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ypanel/internal/crypto"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("record not found")

type Store struct {
	db        *sql.DB
	dbPath    string
	secretBox *crypto.Box
}

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	LastLoginAt  int64  `json:"last_login_at"`
	LastLoginIP  string `json:"last_login_ip"`
	CreatedAt    int64  `json:"created_at"`
}

// SiteType defines the 3 supported site archetypes in MVP.
type SiteType string

const (
	SiteTypeProxy  SiteType = "proxy"
	SiteTypeStatic SiteType = "static"
	SiteTypePHP    SiteType = "php"
)

// TLSMode defines how HTTPS certificates are handled for a site.
type TLSMode string

const (
	TLSAuto   TLSMode = "auto"   // Let's Encrypt HTTP-01
	TLSDNS    TLSMode = "dns"    // DNS-01 (wildcard supported, e.g. Cloudflare)
	TLSCustom TLSMode = "custom" // Uploaded PEM cert + key
	TLSOff    TLSMode = "off"    // HTTP only
)

type ProxyRoute struct {
	Path        string `json:"path"`                   // e.g. "/api/*"
	Upstream    string `json:"upstream"`               // e.g. "127.0.0.1:8080" or "api:3000"
	StripPrefix bool   `json:"strip_prefix,omitempty"` // true = handle_path (strip prefix), false = handle
}

type BasicAuthUser struct {
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"` // bcrypt hash for Caddy basic_auth
}

// SiteConfig stores type-specific settings serialized as JSON.
type SiteConfig struct {
	// Reverse Proxy options
	Upstreams        []string          `json:"upstreams,omitempty"`
	ProxyRoutes      []ProxyRoute      `json:"proxy_routes,omitempty"`
	PreserveHost     bool              `json:"preserve_host,omitempty"`
	WebSocket        bool              `json:"websocket,omitempty"`
	InsecureUpstream bool              `json:"insecure_upstream,omitempty"`
	CustomHeaders    map[string]string `json:"custom_headers,omitempty"`
	ProxyTimeoutSec  int               `json:"proxy_timeout_sec,omitempty"` // 0 = default; >0 sets response_header_timeout
	MaxBodyMB        int               `json:"max_body_mb,omitempty"`       // 0 = unlimited; >0 sets request_body max_size
	FlushInterval    string            `json:"flush_interval,omitempty"`    // "-1" for SSE / LLM streaming flush

	// Optional linked Environment Workshop stack
	StackName   string `json:"stack_name,omitempty"`   // e.g. "php-stack"
	PHPUpstream string `json:"php_upstream,omitempty"` // e.g. "ypanel-php-php-stack:9000"

	// Static & PHP options
	RootDir        string `json:"root_dir,omitempty"`        // relative to www dir or absolute path
	PublicSubdir   string `json:"public_subdir,omitempty"`   // e.g. "public" or ""
	IndexFiles     string `json:"index_files,omitempty"`     // e.g. "index.html" or "index.php index.html"
	SPAMode        bool   `json:"spa_mode,omitempty"`        // try_files {path} /index.html
	Browse         bool   `json:"browse,omitempty"`          // directory listing
	CacheMaxAge    string `json:"cache_max_age,omitempty"`   // e.g. "30d"
	PHPVersion     string `json:"php_version,omitempty"`     // "8.2" or "8.3"
	RewritePreset  string `json:"rewrite_preset,omitempty"`  // default | thinkphp | wordpress | custom
	CustomRewrite  string `json:"custom_rewrite,omitempty"`  // custom caddy directives inside site block
	BlockSensitive bool   `json:"block_sensitive,omitempty"` // block .env, .git, *.sql, *.bak

	// Shared options
	Compression bool            `json:"compression,omitempty"` // zstd + gzip
	AccessLog   bool            `json:"access_log,omitempty"`
	CustomCertName string `json:"custom_cert_name,omitempty"`
	BasicAuth   []BasicAuthUser `json:"basic_auth,omitempty"`

	// Custom TLS filenames (stored under caddy/certs/<site-id>/)
	CustomCertFile string `json:"custom_cert_file,omitempty"`
	CustomKeyFile  string `json:"custom_key_file,omitempty"`
	DNSProvider    string `json:"dns_provider,omitempty"` // e.g. "cloudflare"
}

type Site struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Domains        []string   `json:"domains"`
	Type           SiteType   `json:"type"`
	Enabled        bool       `json:"enabled"`
	TLSMode        TLSMode    `json:"tls_mode"`
	Config         SiteConfig `json:"config"`
	ExtraCaddyfile string     `json:"extra_caddyfile"`
	Remark         string     `json:"remark"`
	CreatedAt      int64      `json:"created_at"`
	UpdatedAt      int64      `json:"updated_at"`
}

type AuditLog struct {
	ID        int64  `json:"id"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	IP        string `json:"ip"`
	CreatedAt int64  `json:"created_at"`
}

func Open(dbPath string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	box, _ := crypto.LoadOrCreateKey(filepath.Join(filepath.Dir(dbPath), ".secret.key"))
	s := &Store{db: db, dbPath: dbPath, secretBox: box}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL,
		last_login_at INTEGER NOT NULL DEFAULT 0,
		last_login_ip TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS sites (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		domains_json TEXT NOT NULL,
		type TEXT NOT NULL,
		enabled INTEGER NOT NULL DEFAULT 1,
		tls_mode TEXT NOT NULL DEFAULT 'auto',
		config_json TEXT NOT NULL DEFAULT '{}',
		extra_caddyfile TEXT NOT NULL DEFAULT '',
		remark TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		action TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ok',
		detail TEXT NOT NULL DEFAULT '',
		ip TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	if err := s.migrateDeploy(); err != nil {
		return err
	}
	if err := s.migrateCron(); err != nil {
		return err
	}
	if err := s.migrateStorage(); err != nil {
		return err
	}
	return s.migrateWebhook()
}

// --- Users ---

func (s *Store) UserCount() (int, error) {
	var cnt int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&cnt)
	return cnt, err
}

func (s *Store) CreateUser(username, passwordHash string) (*User, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)`,
		username, passwordHash, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, PasswordHash: passwordHash, CreatedAt: now}, nil
}

func (s *Store) GetUserByUsername(username string) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, last_login_at, last_login_ip, created_at FROM users WHERE username = ?`,
		username,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.LastLoginAt, &u.LastLoginIP, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) GetUserByID(id int64) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, last_login_at, last_login_ip, created_at FROM users WHERE id = ?`,
		id,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.LastLoginAt, &u.LastLoginIP, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) UpdateUserLogin(id int64, ip string) error {
	_, err := s.db.Exec(`UPDATE users SET last_login_at = ?, last_login_ip = ? WHERE id = ?`, time.Now().Unix(), ip, id)
	return err
}

func (s *Store) UpdateUserPassword(id int64, passwordHash string) error {
	_, err := s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, id)
	return err
}

// --- Settings ---

var secretSettingKeys = map[string]bool{
	"cf_api_token":             true,
	"aliyun_access_key_secret": true,
	"dnspod_api_token":         true,
	"github_token":             true,
	"totp_secret":              true,
	"github_oauth_token":       true,
}

func (s *Store) GetRawSettingForTest(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

func (s *Store) GetSetting(key string) (string, error) {
	v, err := s.GetRawSettingForTest(key)
	if err != nil {
		return "", err
	}
	if secretSettingKeys[key] && s.secretBox != nil {
		if dec, dErr := s.secretBox.Decrypt(v); dErr == nil {
			return dec, nil
		}
	}
	return v, nil
}

func (s *Store) SetSetting(key, value string) error {
	stored := value
	if secretSettingKeys[key] && s.secretBox != nil && value != "" {
		if enc, eErr := s.secretBox.Encrypt(value); eErr == nil {
			stored = enc
		}
	}
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, stored,
	)
	return err
}

func (s *Store) GetAllSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if secretSettingKeys[k] && s.secretBox != nil {
			if dec, dErr := s.secretBox.Decrypt(v); dErr == nil {
				v = dec
			}
		}
		out[k] = v
	}
	return out, rows.Err()
}

// --- Sites ---

func scanSite(scanner interface{ Scan(dest ...any) error }) (*Site, error) {
	var st Site
	var domainsJSON, cfgJSON, stType, tlsMode string
	var enabled int
	if err := scanner.Scan(
		&st.ID, &st.Name, &domainsJSON, &stType, &enabled, &tlsMode,
		&cfgJSON, &st.ExtraCaddyfile, &st.Remark, &st.CreatedAt, &st.UpdatedAt,
	); err != nil {
		return nil, err
	}
	st.Type = SiteType(stType)
	st.Enabled = enabled == 1
	st.TLSMode = TLSMode(tlsMode)
	_ = json.Unmarshal([]byte(domainsJSON), &st.Domains)
	_ = json.Unmarshal([]byte(cfgJSON), &st.Config)
	if st.Domains == nil {
		st.Domains = []string{}
	}
	return &st, nil
}

func (s *Store) ListSites() ([]*Site, error) {
	rows, err := s.db.Query(`
		SELECT id, name, domains_json, type, enabled, tls_mode, config_json, extra_caddyfile, remark, created_at, updated_at
		FROM sites ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Site, 0)
	for rows.Next() {
		st, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) GetSite(id int64) (*Site, error) {
	row := s.db.QueryRow(`
		SELECT id, name, domains_json, type, enabled, tls_mode, config_json, extra_caddyfile, remark, created_at, updated_at
		FROM sites WHERE id = ?`, id)
	st, err := scanSite(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return st, err
}

func (s *Store) CreateSite(st *Site) (*Site, error) {
	now := time.Now().Unix()
	domainsJSON, _ := json.Marshal(st.Domains)
	cfgJSON, _ := json.Marshal(st.Config)
	enabled := 0
	if st.Enabled {
		enabled = 1
	}
	res, err := s.db.Exec(`
		INSERT INTO sites (name, domains_json, type, enabled, tls_mode, config_json, extra_caddyfile, remark, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		st.Name, string(domainsJSON), string(st.Type), enabled, string(st.TLSMode),
		string(cfgJSON), st.ExtraCaddyfile, st.Remark, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	st.ID = id
	st.CreatedAt = now
	st.UpdatedAt = now
	return st, nil
}

func (s *Store) UpdateSite(st *Site) error {
	now := time.Now().Unix()
	domainsJSON, _ := json.Marshal(st.Domains)
	cfgJSON, _ := json.Marshal(st.Config)
	enabled := 0
	if st.Enabled {
		enabled = 1
	}
	res, err := s.db.Exec(`
		UPDATE sites SET name=?, domains_json=?, type=?, enabled=?, tls_mode=?, config_json=?, extra_caddyfile=?, remark=?, updated_at=?
		WHERE id=?`,
		st.Name, string(domainsJSON), string(st.Type), enabled, string(st.TLSMode),
		string(cfgJSON), st.ExtraCaddyfile, st.Remark, now, st.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	st.UpdatedAt = now
	return nil
}

func (s *Store) DeleteSite(id int64) error {
	res, err := s.db.Exec(`DELETE FROM sites WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Audit Logs ---

func (s *Store) AddAudit(action, target, status, detail, ip string) {
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (action, target, status, detail, ip, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		action, target, status, detail, ip, time.Now().Unix(),
	)
}

func (s *Store) ListAudits(limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(
		`SELECT id, action, target, status, detail, ip, created_at FROM audit_logs ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.Action, &a.Target, &a.Status, &a.Detail, &a.IP, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// BackupTo creates a consistent hot snapshot of the SQLite database using VACUUM INTO.
func (s *Store) BackupTo(dstPath string) error {
	_ = os.Remove(dstPath)
	escaped := strings.ReplaceAll(dstPath, "'", "''")
	_, err := s.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	return err
}

// SecretKeyPath returns the path to the AES-256-GCM key file alongside the SQLite database.
func (s *Store) SecretKeyPath() string {
	return filepath.Join(filepath.Dir(s.dbPath), ".secret.key")
}

// RestoreFrom validates a candidate SQLite database file and atomically replaces the live database & secret key.
func (s *Store) RestoreFrom(srcDBPath, srcKeyPath string) error {
	chkDB, err := sql.Open("sqlite", "file:"+srcDBPath+"?mode=ro")
	if err != nil {
		return fmt.Errorf("无法打开备份数据库：%w", err)
	}
	var integrity string
	if err := chkDB.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || strings.ToLower(integrity) != "ok" {
		_ = chkDB.Close()
		return fmt.Errorf("备份数据库完整性校验失败：%v (%s)", err, integrity)
	}
	var cnt int
	if err := chkDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('users','sites','settings')`).Scan(&cnt); err != nil || cnt < 3 {
		_ = chkDB.Close()
		return fmt.Errorf("备份文件不是有效的 YiPanel 数据库（缺少核心表）")
	}
	_ = chkDB.Close()

	dbBytes, err := os.ReadFile(srcDBPath)
	if err != nil {
		return err
	}
	var keyBytes []byte
	if srcKeyPath != "" {
		if kb, kErr := os.ReadFile(srcKeyPath); kErr == nil && len(kb) > 0 {
			keyBytes = kb
		}
	}

	_ = s.db.Close()
	_ = os.Remove(s.dbPath + "-wal")
	_ = os.Remove(s.dbPath + "-shm")
	if err := os.WriteFile(s.dbPath, dbBytes, 0o600); err != nil {
		return err
	}
	if len(keyBytes) > 0 {
		_ = os.WriteFile(s.SecretKeyPath(), keyBytes, 0o600)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", s.dbPath)
	newDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	newDB.SetMaxOpenConns(1)
	s.db = newDB
	s.secretBox, _ = crypto.LoadOrCreateKey(s.SecretKeyPath())
	return s.migrate()
}
