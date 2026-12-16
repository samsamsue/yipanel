package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"ypanel/internal/auth"
	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/cronmgr"
	"ypanel/internal/dbops"
	"ypanel/internal/deploy"
	"ypanel/internal/docker"
	"ypanel/internal/files"
	"ypanel/internal/github"
	"ypanel/internal/monitor"
	"ypanel/internal/notify"
	"ypanel/internal/stacks"
	"ypanel/internal/store"
	"ypanel/internal/sysinfo"
)

type Server struct {
	cfg      *config.Config
	store    *store.Store
	auth     *auth.Manager
	caddy    *caddy.Manager
	docker   *docker.Client
	deploy   *deploy.Engine
	github   *github.Client
	stacks   *stacks.Manager
	files    *files.Manager
	dbops    *dbops.Manager
	cron     *cronmgr.Scheduler
	notifier *notify.Dispatcher
	monitor  *monitor.Watchdog
	webFS    fs.FS
	mux      *http.ServeMux
}

func NewServer(cfg *config.Config, st *store.Store, am *auth.Manager, cm *caddy.Manager, dc *docker.Client, de *deploy.Engine, webFS fs.FS) *Server {
	s := &Server{
		cfg:    cfg,
		store:  st,
		auth:   am,
		caddy:  cm,
		docker: dc,
		deploy: de,
		github: github.NewClient(),
		stacks: stacks.NewManager(cfg, dc),
		files:  files.NewManager(cfg),
		dbops:  dbops.NewManager(cfg, dc),
		webFS:  webFS,
		mux:    http.NewServeMux(),
	}
	s.notifier = notify.NewDispatcher(st)
	if de != nil {
		de.SetOnFailure(func(projectName, errMsg string) {
			s.notifier.Emit(notify.Event{
				Type:    notify.EventDeployFailed,
				Level:   notify.LevelError,
				Title:   "Git 自动部署失败：" + projectName,
				Target:  projectName,
				Message: errMsg,
			})
		})
	}
	if pd, err := st.GetSetting("panel_domain"); err == nil && strings.TrimSpace(pd) != "" {
		cm.SetPanelDomain(pd, cfg.ListenAddr)
	}
	s.cron = cronmgr.NewScheduler(st, s.dbops, s.notifier)
	s.cron.Start()
	s.monitor = monitor.NewWatchdog(cfg, st, dc, cm, s.notifier)
	s.monitor.Start()
	s.registerRoutes()
	return s
}

func (s *Server) Close() {
	if s.monitor != nil {
		s.monitor.Stop()
	}
	if s.cron != nil {
		s.cron.Stop()
	}
}

func (s *Server) activeEntrance() string {
	if v, err := s.store.GetSetting("safe_entrance"); err == nil && strings.TrimSpace(v) != "" {
		return normalizePrefix(v)
	}
	return normalizePrefix(s.cfg.SafeEntrance)
}

func normalizePrefix(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Security headers
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "same-origin")

	// Public GitHub webhook endpoints bypass Safe Entrance (verified via HMAC-SHA256)
	if strings.HasPrefix(r.URL.Path, "/api/webhooks/") {
		s.mux.ServeHTTP(w, r)
		return
	}

	// CSRF same-origin protection for browser state-changing API calls
	if (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete || r.Method == http.MethodPatch) &&
		strings.Contains(r.URL.Path, "/api/") && !isSameOriginAllowed(r) {
		writeErr(w, http.StatusForbidden, "跨站请求被安全策略拦截 (CSRF)")
		return
	}

	// Safe entrance gate
	prefix := s.activeEntrance()
	if prefix != "" {
		if r.URL.Path == prefix {
			http.Redirect(w, r, prefix+"/", http.StatusTemporaryRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		if r2.URL.Path == "" {
			r2.URL.Path = "/"
		}
		s.mux.ServeHTTP(w, r2)
		return
	}

	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	// Public auth endpoints
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)

	// Protected API endpoints
	s.mux.Handle("POST /api/auth/password", s.requireAuth(http.HandlerFunc(s.handleChangePassword)))
	s.mux.Handle("GET /api/overview", s.requireAuth(http.HandlerFunc(s.handleOverview)))
	s.mux.Handle("GET /api/system/metrics", s.requireAuth(http.HandlerFunc(s.handleSystemMetrics)))
	s.mux.Handle("POST /api/system/swap", s.requireAuth(http.HandlerFunc(s.handleConfigureSwap)))
	s.mux.Handle("GET /api/sites", s.requireAuth(http.HandlerFunc(s.handleListSites)))
	s.mux.Handle("POST /api/sites", s.requireAuth(http.HandlerFunc(s.handleCreateSite)))
	s.mux.Handle("POST /api/sites/preview", s.requireAuth(http.HandlerFunc(s.handlePreviewSite)))
	s.mux.Handle("PUT /api/sites/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateSite)))
	s.mux.Handle("DELETE /api/sites/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteSite)))
	s.mux.Handle("POST /api/sites/{id}/toggle", s.requireAuth(http.HandlerFunc(s.handleToggleSite)))
	s.mux.Handle("GET /api/sites/{id}/caddyfile", s.requireAuth(http.HandlerFunc(s.handleSiteCaddyfile)))
	s.mux.Handle("GET /api/sites/{id}/logs", s.requireAuth(http.HandlerFunc(s.handleSiteLogs)))
	s.mux.Handle("GET /api/sites/{id}/logs/stream", s.requireAuth(http.HandlerFunc(s.handleSiteLogsStream)))

	s.mux.Handle("GET /api/certs", s.requireAuth(http.HandlerFunc(s.handleListCerts)))
	s.mux.Handle("GET /api/docker/containers", s.requireAuth(http.HandlerFunc(s.handleListContainers)))
	s.mux.Handle("GET /api/docker/containers/stats", s.requireAuth(http.HandlerFunc(s.handleContainerStats)))
	s.mux.Handle("POST /api/docker/containers/{id}/{action}", s.requireAuth(http.HandlerFunc(s.handleContainerAction)))
	s.mux.Handle("DELETE /api/docker/containers/{id}", s.requireAuth(http.HandlerFunc(s.handleRemoveContainer)))
	s.mux.Handle("GET /api/docker/containers/{id}/logs/stream", s.requireAuth(http.HandlerFunc(s.handleContainerLogsStream)))
	s.mux.Handle("GET /api/docker/images", s.requireAuth(http.HandlerFunc(s.handleListImages)))
	s.mux.Handle("DELETE /api/docker/images/{id}", s.requireAuth(http.HandlerFunc(s.handleRemoveImage)))
	s.mux.Handle("POST /api/docker/images/prune", s.requireAuth(http.HandlerFunc(s.handlePruneImages)))
	s.mux.Handle("GET /api/docker/images/pull/stream", s.requireAuth(http.HandlerFunc(s.handlePullImageStream)))
	s.mux.Handle("GET /api/runtimes", s.requireAuth(http.HandlerFunc(s.handleGetRuntimes)))
	s.mux.Handle("POST /api/runtimes/caddy/ensure", s.requireAuth(http.HandlerFunc(s.handleEnsureCaddy)))
	s.mux.Handle("POST /api/runtimes/caddy/reload", s.requireAuth(http.HandlerFunc(s.handleReloadCaddy)))
	s.mux.Handle("POST /api/runtimes/php/{version}/ensure", s.requireAuth(http.HandlerFunc(s.handleEnsurePHP)))

	s.mux.Handle("GET /api/settings", s.requireAuth(http.HandlerFunc(s.handleGetSettings)))
	s.mux.Handle("PUT /api/settings", s.requireAuth(http.HandlerFunc(s.handleUpdateSettings)))
	s.mux.Handle("GET /api/audits", s.requireAuth(http.HandlerFunc(s.handleListAudits)))
	s.mux.Handle("POST /api/system/uninstall", s.requireAuth(http.HandlerFunc(s.handleSystemUninstall)))

	// Git / Vercel-like deployment endpoints
	s.mux.Handle("GET /api/git/projects", s.requireAuth(http.HandlerFunc(s.handleListGitProjects)))
	s.mux.Handle("POST /api/git/projects", s.requireAuth(http.HandlerFunc(s.handleCreateGitProject)))
	s.mux.Handle("PUT /api/git/projects/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateGitProject)))
	s.mux.Handle("DELETE /api/git/projects/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteGitProject)))
	s.mux.Handle("POST /api/git/projects/{id}/deploy", s.requireAuth(http.HandlerFunc(s.handleTriggerDeploy)))
	s.mux.Handle("GET /api/git/projects/{id}/deployments", s.requireAuth(http.HandlerFunc(s.handleListDeployments)))
	s.mux.Handle("GET /api/deployments/{id}/logs", s.requireAuth(http.HandlerFunc(s.handleDeploymentLogs)))
	s.mux.Handle("GET /api/deployments/{id}/logs/stream", s.requireAuth(http.HandlerFunc(s.handleDeploymentLogsStream)))
	s.mux.Handle("POST /api/deployments/{id}/rollback", s.requireAuth(http.HandlerFunc(s.handleRollbackDeployment)))
	s.mux.Handle("POST /api/git/projects/{id}/install-webhook", s.requireAuth(http.HandlerFunc(s.handleInstallGitHubWebhook)))
	s.mux.HandleFunc("POST /api/webhooks/git/{id}", s.handleGitHubWebhook)

	// GitHub OAuth Device Flow & Repository Picker
	s.mux.Handle("GET /api/github/status", s.requireAuth(http.HandlerFunc(s.handleGitHubStatus)))
	s.mux.Handle("POST /api/github/device/start", s.requireAuth(http.HandlerFunc(s.handleGitHubDeviceStart)))
	s.mux.Handle("POST /api/github/device/poll", s.requireAuth(http.HandlerFunc(s.handleGitHubDevicePoll)))
	s.mux.Handle("POST /api/github/connect-token", s.requireAuth(http.HandlerFunc(s.handleGitHubConnectToken)))
	s.mux.Handle("POST /api/github/disconnect", s.requireAuth(http.HandlerFunc(s.handleGitHubDisconnect)))
	s.mux.Handle("GET /api/github/repos", s.requireAuth(http.HandlerFunc(s.handleGitHubRepos)))
	s.mux.Handle("GET /api/github/repos/{owner}/{repo}/branches", s.requireAuth(http.HandlerFunc(s.handleGitHubBranches)))

	// Environment Workshop & Docker Compose Stacks
	s.mux.Handle("GET /api/stacks/catalog", s.requireAuth(http.HandlerFunc(s.handleStacksCatalog)))
	s.mux.Handle("POST /api/stacks/versions/refresh", s.requireAuth(http.HandlerFunc(s.handleRefreshStackVersions)))
	s.mux.Handle("POST /api/stacks/preview", s.requireAuth(http.HandlerFunc(s.handleStacksPreview)))
	s.mux.Handle("GET /api/stacks/env-presets", s.requireAuth(http.HandlerFunc(s.handleStackEnvPresets)))
	s.mux.Handle("GET /api/stacks/targets", s.requireAuth(http.HandlerFunc(s.handleStackBindTargets)))
	s.mux.Handle("GET /api/stacks", s.requireAuth(http.HandlerFunc(s.handleListStacks)))
	s.mux.Handle("POST /api/stacks", s.requireAuth(http.HandlerFunc(s.handleCreateStack)))
	s.mux.Handle("GET /api/stacks/{name}", s.requireAuth(http.HandlerFunc(s.handleGetStack)))
	s.mux.Handle("PUT /api/stacks/{name}", s.requireAuth(http.HandlerFunc(s.handleUpdateStack)))
	s.mux.Handle("GET /api/stacks/{name}/files", s.requireAuth(http.HandlerFunc(s.handleGetStackFiles)))
	s.mux.Handle("PUT /api/stacks/{name}/files", s.requireAuth(http.HandlerFunc(s.handleUpdateStackFiles)))
	s.mux.Handle("DELETE /api/stacks/{name}", s.requireAuth(http.HandlerFunc(s.handleDeleteStack)))
	s.mux.Handle("GET /api/stacks/{name}/action/stream", s.requireAuth(http.HandlerFunc(s.handleStackActionStream)))
	s.mux.Handle("GET /api/stacks/{name}/logs/stream", s.requireAuth(http.HandlerFunc(s.handleStackLogsStream)))

	// Sandboxed File Manager
	s.mux.Handle("GET /api/files/list", s.requireAuth(http.HandlerFunc(s.handleFilesList)))
	s.mux.Handle("GET /api/files/content", s.requireAuth(http.HandlerFunc(s.handleFilesRead)))
	s.mux.Handle("PUT /api/files/content", s.requireAuth(http.HandlerFunc(s.handleFilesWrite)))
	s.mux.Handle("POST /api/files/mkdir", s.requireAuth(http.HandlerFunc(s.handleFilesMkdir)))
	s.mux.Handle("POST /api/files/rename", s.requireAuth(http.HandlerFunc(s.handleFilesRename)))
	s.mux.Handle("DELETE /api/files", s.requireAuth(http.HandlerFunc(s.handleFilesDelete)))
	s.mux.Handle("POST /api/files/upload", s.requireAuth(http.HandlerFunc(s.handleFilesUpload)))
	s.mux.Handle("POST /api/files/unzip", s.requireAuth(http.HandlerFunc(s.handleFilesUnzip)))
	s.mux.Handle("POST /api/files/chmod", s.requireAuth(http.HandlerFunc(s.handleFilesChmod)))

	// Databases & Backups
	s.mux.Handle("GET /api/databases", s.requireAuth(http.HandlerFunc(s.handleListDatabases)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/backup", s.requireAuth(http.HandlerFunc(s.handleBackupDatabase)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/restore", s.requireAuth(http.HandlerFunc(s.handleRestoreDatabase)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/import", s.requireAuth(http.HandlerFunc(s.handleImportDatabase)))
	s.mux.Handle("GET /api/databases/{stack}/{type}/manage", s.requireAuth(http.HandlerFunc(s.handleManageDatabase)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/schemas", s.requireAuth(http.HandlerFunc(s.handleCreateSchema)))
	s.mux.Handle("DELETE /api/databases/{stack}/{type}/schemas/{db}", s.requireAuth(http.HandlerFunc(s.handleDropSchema)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/schemas/{db}/backup", s.requireAuth(http.HandlerFunc(s.handleBackupNamedSchema)))
	s.mux.Handle("POST /api/databases/{stack}/{type}/users/password", s.requireAuth(http.HandlerFunc(s.handleChangeDBUserPassword)))
	s.mux.Handle("DELETE /api/databases/{stack}/{type}/users", s.requireAuth(http.HandlerFunc(s.handleDropDBUser)))
	s.mux.Handle("GET /api/databases/backups/download", s.requireAuth(http.HandlerFunc(s.handleDownloadBackup)))
	s.mux.Handle("DELETE /api/databases/backups", s.requireAuth(http.HandlerFunc(s.handleDeleteBackup)))
	s.mux.Handle("POST /api/databases/backups/upload-remote", s.requireAuth(http.HandlerFunc(s.handleUploadBackupToRemote)))

	// Incremental Backup Snapshot Chains & Point-in-Time Restore
	s.mux.Handle("GET /api/backups/chains", s.requireAuth(http.HandlerFunc(s.handleListBackupChains)))
	s.mux.Handle("POST /api/backups/preview-dir", s.requireAuth(http.HandlerFunc(s.handlePreviewDirBackup)))
	s.mux.Handle("GET /api/backups/chains/inspect", s.requireAuth(http.HandlerFunc(s.handleInspectBackupArchive)))
	s.mux.Handle("GET /api/backups/chains/extract", s.requireAuth(http.HandlerFunc(s.handleExtractArchiveFile)))
	s.mux.Handle("GET /api/backups/chains/{id}/dry-run", s.requireAuth(http.HandlerFunc(s.handleDryRunBackupChain)))
	s.mux.Handle("POST /api/backups/chains/{id}/snapshot", s.requireAuth(http.HandlerFunc(s.handleRunChainSnapshot)))
	s.mux.Handle("POST /api/backups/chains/{id}/restore", s.requireAuth(http.HandlerFunc(s.handleRestoreBackupChain)))
	s.mux.Handle("POST /api/backups/chains/{id}/reset", s.requireAuth(http.HandlerFunc(s.handleResetBackupChain)))
	s.mux.Handle("DELETE /api/backups/chains/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteBackupChain)))

	// Remote Storage (S3 / WebDAV / SFTP / Local)
	s.mux.Handle("GET /api/storage", s.requireAuth(http.HandlerFunc(s.handleListStorageTargets)))
	s.mux.Handle("POST /api/storage", s.requireAuth(http.HandlerFunc(s.handleCreateStorageTarget)))
	s.mux.Handle("POST /api/storage/test-config", s.requireAuth(http.HandlerFunc(s.handleTestStorageConfig)))
	s.mux.Handle("GET /api/storage/{id}", s.requireAuth(http.HandlerFunc(s.handleGetStorageTarget)))
	s.mux.Handle("PUT /api/storage/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateStorageTarget)))
	s.mux.Handle("DELETE /api/storage/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteStorageTarget)))
	s.mux.Handle("POST /api/storage/{id}/default", s.requireAuth(http.HandlerFunc(s.handleSetDefaultStorageTarget)))
	s.mux.Handle("POST /api/storage/{id}/test", s.requireAuth(http.HandlerFunc(s.handleTestStorageTarget)))
	s.mux.Handle("GET /api/storage/{id}/objects", s.requireAuth(http.HandlerFunc(s.handleListStorageObjects)))
	s.mux.Handle("GET /api/storage/{id}/objects/download", s.requireAuth(http.HandlerFunc(s.handleDownloadStorageObject)))
	s.mux.Handle("POST /api/storage/{id}/objects/upload", s.requireAuth(http.HandlerFunc(s.handleUploadStorageObject)))
	s.mux.Handle("DELETE /api/storage/{id}/objects", s.requireAuth(http.HandlerFunc(s.handleDeleteStorageObject)))
	s.mux.Handle("POST /api/storage/{id}/objects/restore-db", s.requireAuth(http.HandlerFunc(s.handleRestoreFromStorageObject)))

	// Outgoing Alert Webhooks & Delivery Logs
	s.mux.Handle("GET /api/notifications/webhooks", s.requireAuth(http.HandlerFunc(s.handleListWebhooks)))
	s.mux.Handle("POST /api/notifications/webhooks", s.requireAuth(http.HandlerFunc(s.handleCreateWebhook)))
	s.mux.Handle("GET /api/notifications/webhooks/{id}", s.requireAuth(http.HandlerFunc(s.handleGetWebhook)))
	s.mux.Handle("PUT /api/notifications/webhooks/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateWebhook)))
	s.mux.Handle("DELETE /api/notifications/webhooks/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteWebhook)))
	s.mux.Handle("POST /api/notifications/webhooks/{id}/toggle", s.requireAuth(http.HandlerFunc(s.handleToggleWebhook)))
	s.mux.Handle("POST /api/notifications/webhooks/{id}/test", s.requireAuth(http.HandlerFunc(s.handleTestWebhook)))

	// Cron Scheduler
	s.mux.Handle("GET /api/cron", s.requireAuth(http.HandlerFunc(s.handleListCronJobs)))
	s.mux.Handle("POST /api/cron", s.requireAuth(http.HandlerFunc(s.handleCreateCronJob)))
	s.mux.Handle("PUT /api/cron/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateCronJob)))
	s.mux.Handle("DELETE /api/cron/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteCronJob)))
	s.mux.Handle("POST /api/cron/{id}/run", s.requireAuth(http.HandlerFunc(s.handleRunCronJob)))

	// TOTP 2FA
	s.mux.Handle("GET /api/auth/2fa/status", s.requireAuth(http.HandlerFunc(s.handle2FAStatus)))
	s.mux.Handle("POST /api/auth/2fa/setup", s.requireAuth(http.HandlerFunc(s.handle2FASetup)))
	s.mux.Handle("POST /api/auth/2fa/enable", s.requireAuth(http.HandlerFunc(s.handle2FAEnable)))
	s.mux.Handle("POST /api/auth/2fa/disable", s.requireAuth(http.HandlerFunc(s.handle2FADisable)))

	// Custom TLS Certificates
	s.mux.Handle("POST /api/certs/custom", s.requireAuth(http.HandlerFunc(s.handleUploadCustomCert)))
	s.mux.Handle("DELETE /api/certs/custom/{name}", s.requireAuth(http.HandlerFunc(s.handleDeleteCustomCert)))

	// Monitor Watchdog
	s.mux.Handle("GET /api/monitor/status", s.requireAuth(http.HandlerFunc(s.handleMonitorStatus)))
	s.mux.Handle("PUT /api/monitor/config", s.requireAuth(http.HandlerFunc(s.handleUpdateMonitorConfig)))
	s.mux.Handle("POST /api/monitor/check", s.requireAuth(http.HandlerFunc(s.handleRunMonitorCheck)))

	// Container Streaming Terminal (SSE)
	s.mux.Handle("POST /api/docker/containers/{id}/exec/stream", s.requireAuth(http.HandlerFunc(s.handleContainerExecStream)))

	// Host Firewall & Listening Ports
	s.mux.Handle("GET /api/firewall", s.requireAuth(http.HandlerFunc(s.handleInspectFirewall)))
	s.mux.Handle("POST /api/firewall/block-ip", s.requireAuth(http.HandlerFunc(s.handleFirewallBlockIP)))
	s.mux.Handle("POST /api/firewall/unblock-ip", s.requireAuth(http.HandlerFunc(s.handleFirewallUnblockIP)))
	s.mux.Handle("GET /api/security/threats", s.requireAuth(http.HandlerFunc(s.handleSecurityThreats)))
	s.mux.Handle("POST /api/firewall/rules", s.requireAuth(http.HandlerFunc(s.handleAddFirewallRule)))
	s.mux.Handle("DELETE /api/firewall/rules/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteFirewallRule)))
	s.mux.Handle("POST /api/firewall/toggle", s.requireAuth(http.HandlerFunc(s.handleToggleFirewall)))

	// Panel Config Migration Backup & Restore
	s.mux.Handle("GET /api/system/backup/export", s.requireAuth(http.HandlerFunc(s.handleExportPanelBackup)))
	s.mux.Handle("POST /api/system/backup/restore", s.requireAuth(http.HandlerFunc(s.handleRestorePanelBackup)))

	// Panel Self-Update (GitHub Releases + SHA256 verify + atomic swap)
	s.mux.Handle("GET /api/system/update/check", s.requireAuth(http.HandlerFunc(s.handleCheckUpdate)))
	s.mux.Handle("POST /api/system/update/apply", s.requireAuth(http.HandlerFunc(s.handleApplyUpdate)))

	// Embedded Vue SPA fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

type ctxKey string

const userCtxKey ctxKey = "user"

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.auth.AuthenticateRequest(r)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentUser(r *http.Request) *store.User {
	u, _ := r.Context().Value(userCtxKey).(*store.User)
	return u
}

var validPanelThemes = map[string]bool{
	"slate":   true,
	"indigo":  true,
	"emerald": true,
	"sky":     true,
	"violet":  true,
	"amber":   true,
	"rose":    true,
	"teal":    true,
	"custom":  true,
}

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var validSidebarStyles = map[string]bool{
	"light":  true,
	"tinted": true,
	"dark":   true,
}

func (s *Server) panelAppearance() (theme, sidebarStyle, title, customColor string) {
	theme, _ = s.store.GetSetting("panel_theme")
	if !validPanelThemes[theme] {
		theme = "slate"
	}
	sidebarStyle, _ = s.store.GetSetting("panel_sidebar_style")
	if !validSidebarStyles[sidebarStyle] {
		sidebarStyle = "light"
	}
	title, _ = s.store.GetSetting("panel_title")
	title = strings.TrimSpace(title)
	customColor, _ = s.store.GetSetting("panel_custom_color")
	customColor = strings.ToLower(strings.TrimSpace(customColor))
	if !hexColorRe.MatchString(customColor) {
		customColor = "#4f46e5"
	}
	return theme, sidebarStyle, title, customColor
}

// --- Auth Handlers ---

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	cnt, _ := s.store.UserCount()
	u, err := s.auth.AuthenticateRequest(r)
	theme, sidebarStyle, title, customColor := s.panelAppearance()
	resp := map[string]any{
		"initialized":         cnt > 0,
		"authenticated":       err == nil && u != nil,
		"dev_mode":            s.cfg.DevMode,
		"version":             AppVersion,
		"entrance":            s.activeEntrance(),
		"panel_theme":         theme,
		"panel_sidebar_style": sidebarStyle,
		"panel_title":         title,
		"panel_custom_color":  customColor,
	}
	if u != nil {
		resp["user"] = u
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	cnt, err := s.store.UserCount()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cnt > 0 {
		writeErr(w, http.StatusForbidden, "管理员已初始化，请直接登录")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if len(body.Username) < 3 || len(body.Password) < 8 {
		writeErr(w, http.StatusBadRequest, "用户名至少 3 位，密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	u, err := s.store.CreateUser(body.Username, hash)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ip := auth.ClientIP(r)
	_ = s.store.UpdateUserLogin(u.ID, ip)
	s.store.AddAudit("auth.setup", u.Username, "ok", "初始化管理员账号", ip)
	s.auth.IssueSession(w, r, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	ip := auth.ClientIP(r)
	if wait := s.auth.CheckRateLimit(ip); wait > 0 {
		writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("登录失败次数过多，请 %d 分钟后再试", int(wait.Minutes())+1))
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	u, err := s.store.GetUserByUsername(strings.TrimSpace(body.Username))
	if err != nil || !auth.VerifyPassword(body.Password, u.PasswordHash) {
		s.auth.RecordFailure(ip)
		s.store.AddAudit("auth.login", body.Username, "fail", "账号或密码错误", ip)
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if s.is2FAEnabled() {
		if strings.TrimSpace(body.TOTPCode) == "" {
			writeJSON(w, http.StatusOK, map[string]any{"totp_required": true})
			return
		}
		ok, mode := s.verify2FAOrRecovery(body.TOTPCode)
		if !ok {
			s.auth.RecordFailure(ip)
			s.store.AddAudit("auth.login", u.Username, "fail", "二次验证码无效", ip)
			writeErr(w, http.StatusUnauthorized, "二次验证码或恢复码错误")
			return
		}
		if mode == "recovery" {
			s.store.AddAudit("auth.login", u.Username, "ok", "通过一次性恢复码完成 2FA 登录", ip)
		}
	}
	s.auth.ClearFailures(ip)
	_ = s.store.UpdateUserLogin(u.ID, ip)
	s.store.AddAudit("auth.login", u.Username, "ok", "登录成功", ip)
	s.auth.IssueSession(w, r, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var body struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !auth.VerifyPassword(body.OldPassword, u.PasswordHash) {
		writeErr(w, http.StatusBadRequest, "原密码不正确")
		return
	}
	if len(body.NewPassword) < 8 {
		writeErr(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.UpdateUserPassword(u.ID, hash); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.AddAudit("auth.password", u.Username, "ok", "修改密码", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Overview ---

func (s *Server) handleConfigureSwap(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SizeMB int `json:"size_mb"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := sysinfo.ConfigureSwap(body.SizeMB); err != nil {
		s.store.AddAudit("system.swap", strconv.Itoa(body.SizeMB)+"MB", "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := fmt.Sprintf("已配置 %d MB Swap (/swapfile)", body.SizeMB)
	if body.SizeMB == 0 {
		msg = "已关闭并移除 /swapfile"
	}
	s.store.AddAudit("system.swap", strconv.Itoa(body.SizeMB)+"MB", "ok", msg, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg, "metrics": sysinfo.Collect(s.cfg.DataDir)})
}

func (s *Server) handleSystemMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, sysinfo.Collect(s.cfg.DataDir))
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	sites, _ := s.store.ListSites()
	certs := s.caddy.ListCerts()
	caddySt := s.caddy.Status()
	dockerInfo := s.docker.Info(r.Context())

	enabledCount := 0
	httpsCount := 0
	byType := map[string]int{"proxy": 0, "static": 0, "php": 0}
	for _, st := range sites {
		if st.Enabled {
			enabledCount++
		}
		if st.TLSMode != store.TLSOff {
			httpsCount++
		}
		byType[string(st.Type)]++
	}
	expiringCerts := 0
	for _, c := range certs {
		if c.Status != "valid" {
			expiringCerts++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sites_total":    len(sites),
		"sites_enabled":  enabledCount,
		"sites_https":    httpsCount,
		"sites_by_type":  byType,
		"certs_total":    len(certs),
		"certs_warning":  expiringCerts,
		"caddy":          caddySt,
		"docker":         dockerInfo,
		"data_dir":       s.cfg.DataDir,
		"dev_mode":       s.cfg.DevMode,
	})
}

// --- Sites CRUD ---

type siteRequest struct {
	Name           string           `json:"name"`
	Domains        []string         `json:"domains"`
	Type           store.SiteType   `json:"type"`
	Enabled        *bool            `json:"enabled"`
	TLSMode        store.TLSMode    `json:"tls_mode"`
	Config         store.SiteConfig `json:"config"`
	ExtraCaddyfile string           `json:"extra_caddyfile"`
	Remark         string           `json:"remark"`
	BasicAuthPlain []struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"basic_auth_plain,omitempty"`
	CustomCertPEM string `json:"custom_cert_pem,omitempty"`
	CustomKeyPEM  string `json:"custom_key_pem,omitempty"`
}

func sanitizeSiteRequest(req *siteRequest, existing *store.Site) (*store.Site, error) {
	var cleanDomains []string
	seen := make(map[string]bool)
	for _, d := range req.Domains {
		d = strings.TrimSpace(strings.ToLower(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		cleanDomains = append(cleanDomains, d)
	}
	if len(cleanDomains) == 0 {
		return nil, errors.New("请至少填写一个有效域名")
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = cleanDomains[0]
	}

	if req.Type != store.SiteTypeProxy && req.Type != store.SiteTypeStatic && req.Type != store.SiteTypePHP {
		return nil, errors.New("站点类型必须是 proxy / static / php")
	}
	if req.TLSMode == "" {
		req.TLSMode = store.TLSAuto
	}

	cfg := req.Config
	// Strip mode-irrelevant stale fields so site config JSON stays clean across mode migrations
	switch req.Type {
	case store.SiteTypeProxy:
		cfg.PHPUpstream = ""
		cfg.PHPVersion = ""
		cfg.RootDir = ""
		cfg.PublicSubdir = ""
		cfg.IndexFiles = ""
		cfg.SPAMode = false
		cfg.Browse = false
		cfg.CacheMaxAge = ""
		cfg.RewritePreset = ""
		cfg.CustomRewrite = ""
		cfg.BlockSensitive = false
	case store.SiteTypeStatic:
		cfg.Upstreams = nil
		cfg.ProxyRoutes = nil
		cfg.PreserveHost = false
		cfg.WebSocket = false
		cfg.InsecureUpstream = false
		cfg.CustomHeaders = nil
		cfg.ProxyTimeoutSec = 0
		cfg.FlushInterval = ""
		cfg.MaxBodyMB = 0
		cfg.StackName = ""
		cfg.PHPUpstream = ""
		cfg.PHPVersion = ""
		cfg.RewritePreset = ""
		cfg.CustomRewrite = ""
	case store.SiteTypePHP:
		cfg.Upstreams = nil
		cfg.ProxyRoutes = nil
		cfg.PreserveHost = false
		cfg.WebSocket = false
		cfg.InsecureUpstream = false
		cfg.CustomHeaders = nil
		cfg.ProxyTimeoutSec = 0
		cfg.FlushInterval = ""
		cfg.SPAMode = false
		cfg.Browse = false
	}
	// Hash any newly supplied BasicAuth plaintext entries
	if len(req.BasicAuthPlain) > 0 {
		var users []store.BasicAuthUser
		for _, pair := range req.BasicAuthPlain {
			u := strings.TrimSpace(pair.Username)
			if u == "" {
				continue
			}
			if pair.Password != "" {
				h, err := bcrypt.GenerateFromPassword([]byte(pair.Password), bcrypt.DefaultCost)
				if err != nil {
					return nil, err
				}
				users = append(users, store.BasicAuthUser{Username: u, PasswordHash: string(h)})
			} else if existing != nil {
				// Preserve existing password hash if password left blank on edit
				for _, old := range existing.Config.BasicAuth {
					if old.Username == u {
						users = append(users, old)
						break
					}
				}
			}
		}
		cfg.BasicAuth = users
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	st := &store.Site{
		Name:           name,
		Domains:        cleanDomains,
		Type:           req.Type,
		Enabled:        enabled,
		TLSMode:        req.TLSMode,
		Config:         cfg,
		ExtraCaddyfile: req.ExtraCaddyfile,
		Remark:         strings.TrimSpace(req.Remark),
	}
	if existing != nil {
		st.ID = existing.ID
	}
	return st, nil
}

func (s *Server) caddyEnvAndImage(overrideImage string) (string, []string) {
	image := strings.TrimSpace(overrideImage)
	var envVars []string
	if cf, err := s.store.GetSetting("cf_api_token"); err == nil && cf != "" {
		envVars = append(envVars, "CF_API_TOKEN="+cf)
		if image == "" {
			image = "caddybuilds/caddy-cloudflare:latest"
		}
	}
	if ak, err := s.store.GetSetting("aliyun_access_key_id"); err == nil && ak != "" {
		envVars = append(envVars, "ALIYUN_ACCESS_KEY_ID="+ak)
	}
	if as, err := s.store.GetSetting("aliyun_access_key_secret"); err == nil && as != "" {
		envVars = append(envVars, "ALIYUN_ACCESS_KEY_SECRET="+as)
	}
	if dp, err := s.store.GetSetting("dnspod_api_token"); err == nil && dp != "" {
		envVars = append(envVars, "DNSPOD_API_TOKEN="+dp)
	}
	return image, envVars
}

func (s *Server) syncSitesAndCaddyPorts(ctx context.Context, sites []*store.Site) (*caddy.SyncResult, error) {
	syncRes, err := s.caddy.SyncAll(sites, s.acmeEmail())
	if err != nil {
		return syncRes, err
	}
	if s.docker == nil {
		return syncRes, nil
	}
	wantPorts := caddy.ExtractCustomPorts(sites)
	if exists, drift := s.docker.CaddyNeedsPortSync(ctx, wantPorts); exists && drift {
		image, envVars := s.caddyEnvAndImage("")
		if rErr := s.docker.EnsureCaddyWithPorts(ctx, image, envVars, wantPorts, true); rErr != nil {
			return syncRes, rErr
		}
		// Wait briefly for Caddy Admin API to come back online after container recreation
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			if s.caddy.Status().Reachable {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		return s.caddy.SyncAll(sites, s.acmeEmail())
	}
	return syncRes, nil
}

func (s *Server) acmeEmail() string {
	v, _ := s.store.GetSetting("acme_email")
	return strings.TrimSpace(v)
}

func (s *Server) handleListSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.store.ListSites()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	certs := s.caddy.ListCerts()
	certByDomain := make(map[string]caddy.CertInfo, len(certs))
	for _, c := range certs {
		certByDomain[strings.ToLower(c.Domain)] = c
		for _, san := range c.SANs {
			certByDomain[strings.ToLower(san)] = c
		}
	}

	type siteWithCert struct {
		*store.Site
		Cert *caddy.CertInfo `json:"cert,omitempty"`
	}
	out := make([]siteWithCert, 0, len(sites))
	for _, st := range sites {
		item := siteWithCert{Site: st}
		for _, d := range st.Domains {
			if c, ok := certByDomain[strings.ToLower(d)]; ok {
				cc := c
				item.Cert = &cc
				break
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": out})
}

func (s *Server) handlePreviewSite(w http.ResponseWriter, r *http.Request) {
	var req siteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st, err := sanitizeSiteRequest(&req, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	content, err := caddy.RenderSite(st)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"caddyfile": content})
}

func (s *Server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var req siteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st, err := sanitizeSiteRequest(&req, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.store.CreateSite(st)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if created.TLSMode == store.TLSCustom && req.CustomCertPEM != "" && req.CustomKeyPEM != "" {
		if err := s.caddy.SaveCustomCert(created.ID, req.CustomCertPEM, req.CustomKeyPEM); err != nil {
			_ = s.store.DeleteSite(created.ID)
			writeErr(w, http.StatusInternalServerError, "保存自定义证书失败: "+err.Error())
			return
		}
	}

	allSites, _ := s.store.ListSites()
	syncRes, err := s.syncSitesAndCaddyPorts(r.Context(), allSites)
	if err != nil {
		_ = s.store.DeleteSite(created.ID)
		s.store.AddAudit("site.create", created.Name, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("site.create", created.Name, "ok", strings.Join(created.Domains, ","), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"site": created, "sync": syncRes})
}

func (s *Server) handleUpdateSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	existing, err := s.store.GetSite(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	var req siteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	updated, err := sanitizeSiteRequest(&req, existing)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if updated.TLSMode == store.TLSCustom && req.CustomCertPEM != "" && req.CustomKeyPEM != "" {
		if err := s.caddy.SaveCustomCert(updated.ID, req.CustomCertPEM, req.CustomKeyPEM); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存自定义证书失败: "+err.Error())
			return
		}
	}
	if err := s.store.UpdateSite(updated); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	allSites, _ := s.store.ListSites()
	syncRes, err := s.syncSitesAndCaddyPorts(r.Context(), allSites)
	if err != nil {
		// Rollback DB record to existing state on Caddy validation/reload failure
		_ = s.store.UpdateSite(existing)
		s.store.AddAudit("site.update", updated.Name, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("site.update", updated.Name, "ok", strings.Join(updated.Domains, ","), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"site": updated, "sync": syncRes})
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	existing, err := s.store.GetSite(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	if err := s.store.DeleteSite(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	allSites, _ := s.store.ListSites()
	syncRes, err := s.syncSitesAndCaddyPorts(r.Context(), allSites)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "删除后重载 Caddy 失败: "+err.Error())
		return
	}
	s.store.AddAudit("site.delete", existing.Name, "ok", strings.Join(existing.Domains, ","), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sync": syncRes})
}

func (s *Server) handleToggleSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	st, err := s.store.GetSite(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	prev := st.Enabled
	st.Enabled = !st.Enabled
	if err := s.store.UpdateSite(st); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	allSites, _ := s.store.ListSites()
	syncRes, err := s.syncSitesAndCaddyPorts(r.Context(), allSites)
	if err != nil {
		st.Enabled = prev
		_ = s.store.UpdateSite(st)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	stateText := "启用"
	if !st.Enabled {
		stateText = "停用"
	}
	s.store.AddAudit("site.toggle", st.Name, "ok", stateText, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"site": st, "sync": syncRes})
}

func (s *Server) handleSiteCaddyfile(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	st, err := s.store.GetSite(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	content, err := caddy.RenderSite(st)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"filename":  caddy.SiteFilename(st),
		"caddyfile": content,
	})
}

func (s *Server) handleSiteLogs(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	kw := r.URL.Query().Get("q")
	lines, err := s.caddy.ReadLogTail(id, limit, kw)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (s *Server) handleSiteLogsStream(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效站点 ID")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	kw := r.URL.Query().Get("q")
	ch := make(chan string, 64)
	go s.caddy.StreamLog(r.Context(), id, kw, ch)

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// --- Certs, Docker & Runtimes ---

func (s *Server) handleListCerts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"certs": s.caddy.ListCerts()})
}

func (s *Server) handleContainerStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.docker.GetAllContainerStats(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "stats": map[string]any{}, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "stats": stats})
}

func (s *Server) handleListContainers(w http.ResponseWriter, r *http.Request) {
	list, err := s.docker.ListContainers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available":  false,
			"error":      err.Error(),
			"containers": []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":  true,
		"containers": list,
	})
}

func (s *Server) handleGetRuntimes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"caddy":    s.caddy.Status(),
		"docker":   s.docker.Info(r.Context()),
		"runtimes": s.docker.GetRuntimes(r.Context()),
	})
}

func (s *Server) handleEnsureCaddy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Image    string `json:"image"`
		Recreate bool   `json:"recreate"`
	}
	_ = decodeJSON(r, &body)
	img, envVars := s.caddyEnvAndImage(body.Image)
	allSites, _ := s.store.ListSites()
	extraPorts := caddy.ExtractCustomPorts(allSites)
	if err := s.docker.EnsureCaddyWithPorts(r.Context(), img, envVars, extraPorts, body.Recreate); err != nil {
		s.store.AddAudit("runtime.caddy", "ypanel-caddy", "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := "已拉起/启动 Caddy 容器"
	if body.Recreate {
		detail = "已重建并重启 Caddy 容器（加载最新 DNS 凭据）"
	}
	s.store.AddAudit("runtime.caddy", "ypanel-caddy", "ok", detail, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleContainerAction(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	var err error
	switch action {
	case "start":
		err = s.docker.StartContainer(r.Context(), id)
	case "stop":
		if s.monitor != nil {
			s.monitor.MarkIntentionalStop(id)
			if list, lErr := s.docker.ListContainers(r.Context()); lErr == nil {
				for _, c := range list {
					if c.ID == id || strings.HasPrefix(c.ID, id) || strings.TrimPrefix(c.Name, "/") == id {
						s.monitor.MarkIntentionalStop(c.Name)
					}
				}
			}
		}
		err = s.docker.StopContainer(r.Context(), id)
	case "restart":
		if s.monitor != nil {
			s.monitor.MarkIntentionalStop(id)
		}
		err = s.docker.RestartContainer(r.Context(), id)
	default:
		writeErr(w, http.StatusBadRequest, "不支持的操作: "+action)
		return
	}
	if err != nil {
		s.store.AddAudit("container."+action, id, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("container."+action, id, "ok", "容器操作成功", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRemoveContainer(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	force := r.URL.Query().Get("force") == "1"
	if err := s.docker.RemoveContainer(r.Context(), id, force); err != nil {
		s.store.AddAudit("container.delete", id, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("container.delete", id, "ok", fmt.Sprintf("force=%v", force), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleContainerLogsStream(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan string, 128)
	go s.docker.StreamContainerLogs(r.Context(), id, r.URL.Query().Get("tail"), ch)

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleReloadCaddy(w http.ResponseWriter, r *http.Request) {
	allSites, err := s.store.ListSites()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := s.syncSitesAndCaddyPorts(r.Context(), allSites)
	if err != nil {
		s.store.AddAudit("caddy.reload", "all", "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("caddy.reload", "all", "ok", "全量同步配置成功", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"sync": res})
}

func (s *Server) handleEnsurePHP(w http.ResponseWriter, r *http.Request) {
	ver := r.PathValue("version")
	if err := s.docker.EnsurePHPRuntime(r.Context(), ver); err != nil {
		s.store.AddAudit("runtime.php", "php"+ver, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("runtime.php", "php"+ver, "ok", "已启用 PHP "+ver+" 运行时", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Settings & Audits ---

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	all, _ := s.store.GetAllSettings()
	hasCF := all["cf_api_token"] != ""
	hasGH := all["github_token"] != ""
	theme, sidebarStyle, title, customColor := s.panelAppearance()
	writeJSON(w, http.StatusOK, map[string]any{
		"acme_email":          all["acme_email"],
		"safe_entrance":       s.activeEntrance(),
		"panel_domain":        all["panel_domain"],
		"panel_theme":         theme,
		"panel_sidebar_style": sidebarStyle,
		"panel_title":         title,
		"panel_custom_color":  customColor,
		"listen_addr":      s.cfg.ListenAddr,
		"totp_enabled":     s.is2FAEnabled(),
		"cf_api_token":             maskSecret(all["cf_api_token"]),
		"has_cf_token":             hasCF,
		"aliyun_access_key_id":     all["aliyun_access_key_id"],
		"aliyun_access_key_secret": maskSecret(all["aliyun_access_key_secret"]),
		"dnspod_api_token":         maskSecret(all["dnspod_api_token"]),
		"github_token":     maskSecret(all["github_token"]),
		"has_github_token": hasGH,
		"mirror_mode":      s.mirrorMode(),
		"cron_timezone":    all["cron_timezone"],
		"server_tz":        time.Local.String(),
		"caddy_admin":      s.cfg.CaddyAdmin,
		"data_dir":         s.cfg.DataDir,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AcmeEmail    *string `json:"acme_email"`
		SafeEntrance *string `json:"safe_entrance"`
		PanelDomain  *string `json:"panel_domain"`
		CFAPIToken      *string `json:"cf_api_token"`
		AliyunKeyID     *string `json:"aliyun_access_key_id"`
		AliyunKeySecret *string `json:"aliyun_access_key_secret"`
		DNSPodToken     *string `json:"dnspod_api_token"`
		GitHubToken     *string `json:"github_token"`
		MirrorMode        *string `json:"mirror_mode"`
		CronTimezone      *string `json:"cron_timezone"`
		PanelTheme        *string `json:"panel_theme"`
		PanelSidebarStyle *string `json:"panel_sidebar_style"`
		PanelTitle        *string `json:"panel_title"`
		PanelCustomColor  *string `json:"panel_custom_color"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if body.AcmeEmail != nil {
		_ = s.store.SetSetting("acme_email", strings.TrimSpace(*body.AcmeEmail))
	}
	if body.SafeEntrance != nil {
		_ = s.store.SetSetting("safe_entrance", normalizePrefix(*body.SafeEntrance))
	}
	if body.CFAPIToken != nil && !strings.Contains(*body.CFAPIToken, "****") {
		_ = s.store.SetSetting("cf_api_token", strings.TrimSpace(*body.CFAPIToken))
	}
	if body.AliyunKeyID != nil {
		_ = s.store.SetSetting("aliyun_access_key_id", strings.TrimSpace(*body.AliyunKeyID))
	}
	if body.AliyunKeySecret != nil && !strings.Contains(*body.AliyunKeySecret, "****") {
		_ = s.store.SetSetting("aliyun_access_key_secret", strings.TrimSpace(*body.AliyunKeySecret))
	}
	if body.DNSPodToken != nil && !strings.Contains(*body.DNSPodToken, "****") {
		_ = s.store.SetSetting("dnspod_api_token", strings.TrimSpace(*body.DNSPodToken))
	}
	if body.GitHubToken != nil && !strings.Contains(*body.GitHubToken, "****") {
		_ = s.store.SetSetting("github_token", strings.TrimSpace(*body.GitHubToken))
	}
	if body.MirrorMode != nil {
		mm := "global"
		if strings.EqualFold(strings.TrimSpace(*body.MirrorMode), "cn") {
			mm = "cn"
		}
		_ = s.store.SetSetting("mirror_mode", mm)
	}
	if body.CronTimezone != nil {
		tz := strings.TrimSpace(*body.CronTimezone)
		if tz != "" && !strings.EqualFold(tz, "local") && !strings.EqualFold(tz, "system") {
			if _, err := time.LoadLocation(tz); err != nil {
				writeErr(w, http.StatusBadRequest, "无效的时区名称："+tz)
				return
			}
		} else {
			tz = ""
		}
		_ = s.store.SetSetting("cron_timezone", tz)
	}
	if body.PanelTheme != nil {
		pt := strings.ToLower(strings.TrimSpace(*body.PanelTheme))
		if pt == "" {
			pt = "slate"
		}
		if !validPanelThemes[pt] {
			writeErr(w, http.StatusBadRequest, "不支持的主题名称："+pt)
			return
		}
		_ = s.store.SetSetting("panel_theme", pt)
	}
	if body.PanelSidebarStyle != nil {
		ps := strings.ToLower(strings.TrimSpace(*body.PanelSidebarStyle))
		if ps == "" {
			ps = "light"
		}
		if !validSidebarStyles[ps] {
			writeErr(w, http.StatusBadRequest, "不支持的侧边栏风格："+ps)
			return
		}
		_ = s.store.SetSetting("panel_sidebar_style", ps)
	}
	if body.PanelTitle != nil {
		ptitle := strings.TrimSpace(*body.PanelTitle)
		if utf8.RuneCountInString(ptitle) > 32 {
			writeErr(w, http.StatusBadRequest, "服务器标识名称最多 32 个字符")
			return
		}
		_ = s.store.SetSetting("panel_title", ptitle)
	}
	if body.PanelCustomColor != nil {
		pc := strings.ToLower(strings.TrimSpace(*body.PanelCustomColor))
		if pc != "" {
			if !hexColorRe.MatchString(pc) {
				writeErr(w, http.StatusBadRequest, "自定义主题色格式无效，请使用 #RRGGBB 格式")
				return
			}
			_ = s.store.SetSetting("panel_custom_color", pc)
		}
	}
	var panelSync *caddy.SyncResult
	if body.PanelDomain != nil {
		pd := strings.TrimSpace(*body.PanelDomain)
		prevPD, _ := s.store.GetSetting("panel_domain")
		if pd != "" {
			if _, err := caddy.RenderPanelSite(pd, s.cfg.ListenAddr); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if sites, err := s.store.ListSites(); err == nil {
				for _, st := range sites {
					if !st.Enabled {
						continue
					}
					for _, d := range st.Domains {
						if strings.EqualFold(strings.TrimSpace(d), pd) {
							writeErr(w, http.StatusConflict, fmt.Sprintf("面板域名 %s 与站点「%s」冲突", pd, st.Name))
							return
						}
					}
				}
			}
		}
		s.caddy.SetPanelDomain(pd, s.cfg.ListenAddr)
		sites, _ := s.store.ListSites()
		syncRes, sErr := s.caddy.SyncAll(sites, s.acmeEmail())
		if sErr != nil {
			s.caddy.SetPanelDomain(prevPD, s.cfg.ListenAddr)
			writeErr(w, http.StatusBadRequest, "应用面板 HTTPS 域名失败："+sErr.Error())
			return
		}
		panelSync = syncRes
		_ = s.store.SetSetting("panel_domain", pd)
	}
	pdNow, _ := s.store.GetSetting("panel_domain")
	themeNow, sidebarNow, titleNow, customColorNow := s.panelAppearance()
	s.store.AddAudit("settings.update", "global", "ok", "更新全局配置", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"safe_entrance":       s.activeEntrance(),
		"panel_domain":        pdNow,
		"panel_theme":         themeNow,
		"panel_sidebar_style": sidebarNow,
		"panel_title":         titleNow,
		"panel_custom_color":  customColorNow,
		"sync":                panelSync,
	})
}

func (s *Server) handleListAudits(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	audits, err := s.store.ListAudits(limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audits": audits})
}

func (s *Server) handleSystemUninstall(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var body struct {
		Mode     string `json:"mode"`     // "keep" or "purge"
		Password string `json:"password"` // current admin password
		Confirm  string `json:"confirm"`  // "UNINSTALL" or "DELETE"
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if body.Mode != "keep" && body.Mode != "purge" {
		writeErr(w, http.StatusBadRequest, "卸载模式无效（仅支持 keep 或 purge）")
		return
	}
	if !auth.VerifyPassword(body.Password, u.PasswordHash) {
		s.store.AddAudit("system.uninstall", body.Mode, "fail", "管理员密码校验失败", auth.ClientIP(r))
		writeErr(w, http.StatusUnauthorized, "管理员密码不正确")
		return
	}
	expectedConfirm := "UNINSTALL"
	if body.Mode == "purge" {
		expectedConfirm = "DELETE"
	}
	if strings.TrimSpace(body.Confirm) != expectedConfirm {
		writeErr(w, http.StatusBadRequest, "请输入确认词 "+expectedConfirm)
		return
	}
	if err := scheduleSelfUninstall(s.cfg.DataDir, body.Mode); err != nil {
		s.store.AddAudit("system.uninstall", body.Mode, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("system.uninstall", body.Mode, "ok", "已触发面板一键卸载", auth.ClientIP(r))
	s.auth.ClearSession(w)
	msg := "卸载任务已启动，约 2 秒后服务将自动停止（网站与 Caddy 保持运行）"
	if body.Mode == "purge" {
		msg = "彻底卸载任务已启动，约 2 秒后服务停止并清除全部受管容器与 /opt/ypanel"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// --- Embedded Vue SPA ---

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, http.StatusNotFound, "API endpoint not found")
		return
	}
	cleanPath := strings.TrimPrefix(r.URL.Path, "/")
	if cleanPath == "" {
		cleanPath = "index.html"
	}
	if f, err := s.webFS.Open(cleanPath); err == nil {
		stat, _ := f.Stat()
		_ = f.Close()
		if stat != nil && !stat.IsDir() {
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}
	// Fallback to index.html for Vue Router history mode
	idx, err := s.webFS.Open("index.html")
	if err != nil {
		http.Error(w, "Frontend assets not built. Run: cd web && npm run build", http.StatusServiceUnavailable)
		return
	}
	defer idx.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.Copy(w, idx)
}

// --- Helpers ---

func parseID(raw string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func maskSecret(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}

func isSameOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		u, err := url.Parse(origin)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	ref := strings.TrimSpace(r.Header.Get("Referer"))
	if ref != "" {
		u, err := url.Parse(ref)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

// --- Docker Images ---

func (s *Server) handleListImages(w http.ResponseWriter, r *http.Request) {
	info := s.docker.Info(r.Context())
	if !info.Available {
		writeJSON(w, http.StatusOK, map[string]any{
			"available":      false,
			"images":         []any{},
			"total_size_mb":  0,
			"dangling_count": 0,
			"unused_count":   0,
		})
		return
	}
	imgs, err := s.docker.ListImages(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var totalBytes int64
	dangling := 0
	unused := 0
	for _, im := range imgs {
		totalBytes += im.SizeBytes
		if im.Dangling {
			dangling++
		}
		if !im.InUse {
			unused++
		}
	}
	totalMB := float64(int64(float64(totalBytes)/(1024*1024)*10+0.5)) / 10
	writeJSON(w, http.StatusOK, map[string]any{
		"available":      true,
		"images":         imgs,
		"total_size_mb":  totalMB,
		"dangling_count": dangling,
		"unused_count":   unused,
	})
}

func (s *Server) handleRemoveImage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	force := r.URL.Query().Get("force") == "1"
	if err := s.docker.RemoveImage(r.Context(), id, force); err != nil {
		s.store.AddAudit("image.delete", id, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("image.delete", id, "ok", fmt.Sprintf("force=%v", force), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePruneImages(w http.ResponseWriter, r *http.Request) {
	var body struct {
		All bool `json:"all"`
	}
	_ = decodeJSON(r, &body)
	cnt, reclaimed, err := s.docker.PruneImages(r.Context(), body.All)
	if err != nil {
		s.store.AddAudit("image.prune", "docker", "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	mb := float64(int64(float64(reclaimed)/(1024*1024)*10+0.5)) / 10
	s.store.AddAudit("image.prune", "docker", "ok", fmt.Sprintf("all=%v deleted=%d reclaimed=%.1fMB", body.All, cnt, mb), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"deleted":      cnt,
		"reclaimed_mb": mb,
	})
}

func (s *Server) handlePullImageStream(w http.ResponseWriter, r *http.Request) {
	image := strings.TrimSpace(r.URL.Query().Get("image"))
	if image == "" {
		writeErr(w, http.StatusBadRequest, "请输入镜像名称")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	s.store.AddAudit("image.pull", image, "ok", "拉取镜像", auth.ClientIP(r))

	ch := make(chan string, 128)
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.docker.StreamPullImage(r.Context(), image, ch)
	}()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-ch:
			if !open {
				err := <-errCh
				status := "ok"
				msg := ""
				if err != nil {
					status = "error"
					msg = err.Error()
				}
				b, _ := json.Marshal(map[string]string{"status": status, "error": msg})
				_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
				flusher.Flush()
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}
