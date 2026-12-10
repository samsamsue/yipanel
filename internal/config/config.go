package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config holds runtime configuration for YiPanel.
type Config struct {
	ListenAddr   string // e.g. "127.0.0.1:8090"
	DataDir      string // e.g. "/opt/ypanel" or "./.ypanel-dev"
	CaddyAdmin     string // e.g. "http://127.0.0.1:2019"
	CaddyHTTPPort  string // host port mapped to Caddy :80 (default "80")
	CaddyHTTPSPort string // host port mapped to Caddy :443 (default "443")
	DockerSocket   string // e.g. "/var/run/docker.sock"
	SafeEntrance string // optional URL prefix e.g. "/_yp_abc123", empty = "/"
	DevMode      bool   // true when running locally without Linux systemd/Docker
}

func Load() *Config {
	defaultDataDir := "/opt/ypanel"
	devDefault := false
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		wd, _ := os.Getwd()
		defaultDataDir = filepath.Join(wd, ".ypanel-dev")
		devDefault = true
	}

	dataDir := getEnv("YPANEL_DATA_DIR", defaultDataDir)
	listenAddr := getEnv("YPANEL_LISTEN", "127.0.0.1:8090")
	caddyAdmin := getEnv("YPANEL_CADDY_ADMIN", "http://127.0.0.1:2019")
	caddyHTTPPort := getEnv("YPANEL_CADDY_HTTP_PORT", "80")
	caddyHTTPSPort := getEnv("YPANEL_CADDY_HTTPS_PORT", "443")
	dockerSock := getEnv("YPANEL_DOCKER_SOCK", "/var/run/docker.sock")
	safeEntrance := normalizeEntrance(os.Getenv("YPANEL_ENTRANCE"))
	devMode := devDefault || strings.EqualFold(os.Getenv("YPANEL_DEV"), "1") || strings.EqualFold(os.Getenv("YPANEL_DEV"), "true")

	return &Config{
		ListenAddr:   listenAddr,
		DataDir:      dataDir,
		CaddyAdmin:     strings.TrimRight(caddyAdmin, "/"),
		CaddyHTTPPort:  caddyHTTPPort,
		CaddyHTTPSPort: caddyHTTPSPort,
		DockerSocket:   dockerSock,
		SafeEntrance: safeEntrance,
		DevMode:      devMode,
	}
}

func (c *Config) DBPath() string          { return filepath.Join(c.DataDir, "data", "ypanel.db") }
func (c *Config) CaddyDir() string        { return filepath.Join(c.DataDir, "caddy") }
func (c *Config) CaddyfilePath() string   { return filepath.Join(c.DataDir, "caddy", "Caddyfile") }
func (c *Config) CaddySitesDir() string   { return filepath.Join(c.DataDir, "caddy", "sites") }
func (c *Config) CaddyCertsDir() string   { return filepath.Join(c.DataDir, "caddy", "certs") }
func (c *Config) CaddyDataDir() string    { return filepath.Join(c.DataDir, "caddy", "data") }
func (c *Config) CaddyLogsDir() string    { return filepath.Join(c.DataDir, "caddy", "logs") }
func (c *Config) RuntimeDir() string      { return filepath.Join(c.DataDir, "runtime") }
func (c *Config) SitesWWWDir() string     { return filepath.Join(c.DataDir, "www") }
func (c *Config) BuildsDir() string       { return filepath.Join(c.DataDir, "builds") }
func (c *Config) StacksDir() string       { return filepath.Join(c.DataDir, "stacks") }
func (c *Config) AppsDir() string         { return filepath.Join(c.DataDir, "apps") }
func (c *Config) BackupsDir() string      { return filepath.Join(c.DataDir, "backups") }
func (c *Config) DeployLogsDir() string   { return filepath.Join(c.DataDir, "data", "deploy-logs") }

// EnsureDirs creates the standard directory layout under DataDir.
func (c *Config) EnsureDirs() error {
	dirs := []string{
		filepath.Join(c.DataDir, "data"),
		c.DeployLogsDir(),
		c.CaddyDir(),
		c.CaddySitesDir(),
		c.CaddyCertsDir(),
		c.CaddyDataDir(),
		c.CaddyLogsDir(),
		c.RuntimeDir(),
		c.SitesWWWDir(),
		c.BuildsDir(),
		c.StacksDir(),
		c.AppsDir(),
		c.BackupsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func normalizeEntrance(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || v == "/" {
		return ""
	}
	if !strings.HasPrefix(v, "/") {
		v = "/" + v
	}
	return strings.TrimRight(v, "/")
}

func getEnv(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
