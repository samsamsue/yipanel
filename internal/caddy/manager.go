package caddy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ypanel/internal/config"
	"ypanel/internal/store"
)

type Status struct {
	Reachable bool   `json:"reachable"`
	AdminURL  string `json:"admin_url"`
	Version   string `json:"version"`
	Error     string `json:"error,omitempty"`
}

type SyncResult struct {
	Applied   bool   `json:"applied"`
	Validated bool   `json:"validated"`
	Offline   bool   `json:"offline"`
	Warning   string `json:"warning,omitempty"`
}

type Manager struct {
	cfg             *config.Config
	client          *http.Client
	mu              sync.Mutex
	panelDomain     string
	panelListenAddr string
}

// SetPanelDomain configures an optional dedicated HTTPS domain reverse-proxying YiPanel itself.
func (m *Manager) SetPanelDomain(domain, listenAddr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.panelDomain = strings.TrimSpace(domain)
	if strings.TrimSpace(listenAddr) != "" {
		m.panelListenAddr = strings.TrimSpace(listenAddr)
	}
}

func NewManager(cfg *config.Config) *Manager {
	return &Manager{
		cfg: cfg,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (m *Manager) Status() Status {
	req, err := http.NewRequest(http.MethodGet, m.cfg.CaddyAdmin+"/config/", nil)
	if err != nil {
		return Status{Reachable: false, AdminURL: m.cfg.CaddyAdmin, Error: err.Error()}
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return Status{Reachable: false, AdminURL: m.cfg.CaddyAdmin, Error: err.Error()}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return Status{
		Reachable: resp.StatusCode >= 200 && resp.StatusCode < 500,
		AdminURL:  m.cfg.CaddyAdmin,
		Version:   resp.Header.Get("Server"),
	}
}

// Validate checks Caddyfile syntax using Caddy's native /adapt endpoint when reachable.
func (m *Manager) Validate(caddyfile string) error {
	req, err := http.NewRequest(http.MethodPost, m.cfg.CaddyAdmin+"/adapt", strings.NewReader(caddyfile))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/caddyfile")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("caddy syntax error: %s", extractCaddyErr(body))
	}
	return nil
}

// Load atomically hot-reloads Caddy via POST /load.
func (m *Manager) Load(caddyfile string) error {
	req, err := http.NewRequest(http.MethodPost, m.cfg.CaddyAdmin+"/load", strings.NewReader(caddyfile))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/caddyfile")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("caddy reload failed (%d): %s", resp.StatusCode, extractCaddyErr(body))
	}
	return nil
}

// SyncAll writes human-readable Caddyfile + per-site .caddy files and hot-reloads Caddy with rollback on error.
func (m *Manager) SyncAll(sites []*store.Site, acmeEmail string) (*SyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.cfg.EnsureDirs(); err != nil {
		return nil, err
	}

	combined, err := RenderCombined(sites, acmeEmail)
	if err != nil {
		return nil, err
	}
	if m.panelDomain != "" {
		listen := m.panelListenAddr
		if listen == "" {
			listen = m.cfg.ListenAddr
		}
		pBlock, pErr := RenderPanelSite(m.panelDomain, listen)
		if pErr != nil {
			return nil, pErr
		}
		combined = combined + "\n" + pBlock
	}

	// Ensure static/PHP webroot directories exist on host
	for _, st := range sites {
		if st.Type == store.SiteTypeStatic || st.Type == store.SiteTypePHP {
			_ = m.ensureSiteWebRoot(st)
		}
	}

	// Check if Caddy Admin API is reachable
	st := m.Status()
	if st.Reachable {
		if err := m.Validate(combined); err != nil {
			return nil, err
		}
	}

	// Snapshot existing site files for rollback
	backupFiles, _ := snapshotDir(m.cfg.CaddySitesDir())
	oldMaster, _ := os.ReadFile(m.cfg.CaddyfilePath())

	// Write new files
	if err := m.writeConfigFiles(sites, acmeEmail); err != nil {
		_ = restoreDir(m.cfg.CaddySitesDir(), backupFiles)
		if len(oldMaster) > 0 {
			_ = os.WriteFile(m.cfg.CaddyfilePath(), oldMaster, 0o644)
		}
		return nil, err
	}

	if !st.Reachable {
		return &SyncResult{
			Applied:   false,
			Validated: false,
			Offline:   true,
			Warning:   "配置已写入磁盘，但 Caddy Admin API 暂不可达（启动 Caddy 容器后将自动生效）",
		}, nil
	}

	if err := m.Load(combined); err != nil {
		// Roll back disk files on failed reload
		_ = restoreDir(m.cfg.CaddySitesDir(), backupFiles)
		if len(oldMaster) > 0 {
			_ = os.WriteFile(m.cfg.CaddyfilePath(), oldMaster, 0o644)
		}
		return nil, err
	}

	return &SyncResult{Applied: true, Validated: true, Offline: false}, nil
}

func (m *Manager) writeConfigFiles(sites []*store.Site, acmeEmail string) error {
	// Clean old .caddy files
	entries, err := os.ReadDir(m.cfg.CaddySitesDir())
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".caddy") {
			_ = os.Remove(filepath.Join(m.cfg.CaddySitesDir(), e.Name()))
		}
	}

	for _, st := range sites {
		if !st.Enabled {
			continue
		}
		content, err := RenderSite(st)
		if err != nil {
			return err
		}
		target := filepath.Join(m.cfg.CaddySitesDir(), SiteFilename(st))
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}

	if m.panelDomain != "" {
		listen := m.panelListenAddr
		if listen == "" {
			listen = m.cfg.ListenAddr
		}
		pBlock, pErr := RenderPanelSite(m.panelDomain, listen)
		if pErr != nil {
			return pErr
		}
		if err := os.WriteFile(filepath.Join(m.cfg.CaddySitesDir(), "site-0-ypanel.caddy"), []byte(pBlock), 0o644); err != nil {
			return err
		}
	}

	master := RenderMasterFile(acmeEmail)
	return os.WriteFile(m.cfg.CaddyfilePath(), []byte(master), 0o644)
}

func (m *Manager) ensureSiteWebRoot(st *store.Site) error {
	rel := strings.TrimSpace(st.Config.RootDir)
	if rel == "" {
		if len(st.Domains) > 0 {
			rel = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(st.Domains[0])), "*.")
			rel = safeSlugRe.ReplaceAllString(rel, "_")
		} else {
			rel = fmt.Sprintf("site-%d", st.ID)
		}
	}
	var hostDir string
	if filepath.IsAbs(rel) {
		hostDir = rel
	} else {
		hostDir = filepath.Join(m.cfg.SitesWWWDir(), rel)
	}
	if sub := strings.Trim(strings.TrimSpace(st.Config.PublicSubdir), "/\\"); sub != "" {
		hostDir = filepath.Join(hostDir, sub)
	}
	if err := os.MkdirAll(hostDir, 0o755); err != nil {
		return err
	}

	// Write a friendly starter page only if directory is completely empty
	entries, err := os.ReadDir(hostDir)
	if err != nil || len(entries) > 0 {
		return nil
	}
	domainLabel := st.Name
	if len(st.Domains) > 0 {
		domainLabel = st.Domains[0]
	}
	if st.Type == store.SiteTypePHP {
		starter := fmt.Sprintf("<?php\nheader('Content-Type: text/html; charset=utf-8');\necho '<h1>%s 已就绪</h1><p>PHP ' . PHP_VERSION . ' · Timezone: ' . date_default_timezone_get() . ' · ' . date('Y-m-d H:i:s') . '</p>';\n", domainLabel)
		return os.WriteFile(filepath.Join(hostDir, "index.php"), []byte(starter), 0o644)
	}
	starter := fmt.Sprintf("<!doctype html><html><head><meta charset=\"utf-8\"><title>%s</title></head><body style=\"font-family:system-ui;padding:48px;text-align:center\"><h1>%s 已就绪</h1><p>由 YiPanel + Caddy 驱动</p></body></html>\n", domainLabel, domainLabel)
	return os.WriteFile(filepath.Join(hostDir, "index.html"), []byte(starter), 0o644)
}

// SaveCustomCert persists uploaded PEM certificate & private key for a site.
func (m *Manager) SaveCustomCert(siteID int64, certPEM, keyPEM string) error {
	dir := filepath.Join(m.cfg.CaddyCertsDir(), fmt.Sprintf("site-%d", siteID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), []byte(certPEM), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "privkey.pem"), []byte(keyPEM), 0o600)
}

// ReadLogTail returns the last N lines of a site's access log.
func (m *Manager) ReadLogTail(siteID int64, maxLines int, keyword string) ([]string, error) {
	if maxLines <= 0 || maxLines > 1000 {
		maxLines = 200
	}
	logPath := filepath.Join(m.cfg.CaddyLogsDir(), SiteLogFilename(siteID))
	f, err := os.Open(logPath)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var ring []string
	kw := strings.ToLower(strings.TrimSpace(keyword))
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if kw != "" && !strings.Contains(strings.ToLower(line), kw) {
			continue
		}
		ring = append(ring, line)
		if len(ring) > maxLines {
			ring = ring[len(ring)-maxLines:]
		}
	}
	return ring, sc.Err()
}

// StreamLog tails new lines appended to a site's log file until ctx is canceled.
func (m *Manager) StreamLog(ctx context.Context, siteID int64, keyword string, out chan<- string) {
	defer close(out)
	logPath := filepath.Join(m.cfg.CaddyLogsDir(), SiteLogFilename(siteID))
	kw := strings.ToLower(strings.TrimSpace(keyword))

	// Send initial tail
	if lines, err := m.ReadLogTail(siteID, 100, keyword); err == nil {
		for _, l := range lines {
			select {
			case out <- l:
			case <-ctx.Done():
				return
			}
		}
	}

	var offset int64
	if st, err := os.Stat(logPath); err == nil {
		offset = st.Size()
	}

	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			st, err := os.Stat(logPath)
			if err != nil {
				continue
			}
			if st.Size() < offset {
				offset = 0 // log rotated
			}
			if st.Size() == offset {
				continue
			}
			f, err := os.Open(logPath)
			if err != nil {
				continue
			}
			if _, err := f.Seek(offset, io.SeekStart); err == nil {
				sc := bufio.NewScanner(f)
				sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
				for sc.Scan() {
					line := sc.Text()
					if kw != "" && !strings.Contains(strings.ToLower(line), kw) {
						continue
					}
					select {
					case out <- line:
					case <-ctx.Done():
						_ = f.Close()
						return
					}
				}
				offset, _ = f.Seek(0, io.SeekCurrent)
			}
			_ = f.Close()
		}
	}
}

func snapshotDir(dir string) (map[string][]byte, error) {
	out := make(map[string][]byte)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".caddy") {
			continue
		}
		if data, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			out[e.Name()] = data
		}
	}
	return out, nil
}

func restoreDir(dir string, snap map[string][]byte) error {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".caddy") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	for name, data := range snap {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func extractCaddyErr(body []byte) string {
	var parsed struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error != "" {
		return parsed.Error
	}
	return string(bytes.TrimSpace(body))
}
