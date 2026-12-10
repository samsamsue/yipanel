package caddy

import (
	"strings"
	"testing"

	"ypanel/internal/store"
)

func TestRenderProxySite(t *testing.T) {
	st := &store.Site{
		ID:      1,
		Name:    "OpenList Proxy",
		Domains: []string{"pan.example.com"},
		Type:    store.SiteTypeProxy,
		Enabled: true,
		TLSMode: store.TLSAuto,
		Config: store.SiteConfig{
			Upstreams:   []string{"openlist:5244"},
			Compression: true,
			AccessLog:   true,
			ProxyRoutes: []store.ProxyRoute{
				{Path: "/api/*", Upstream: "127.0.0.1:8080"},
			},
		},
	}

	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite failed: %v", err)
	}
	for _, want := range []string{
		"pan.example.com {",
		"encode zstd gzip",
		"handle /api/* {",
		"reverse_proxy host.docker.internal:8080",
		"reverse_proxy openlist:5244",
		"site-1.log",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rendered Caddyfile to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderPHPSiteWithThinkPHPRewrite(t *testing.T) {
	st := &store.Site{
		ID:      2,
		Name:    "Blog",
		Domains: []string{"blog.example.com", "www.blog.example.com"},
		Type:    store.SiteTypePHP,
		Enabled: true,
		TLSMode: store.TLSAuto,
		Config: store.SiteConfig{
			RootDir:        "blog.example.com",
			PublicSubdir:   "public",
			PHPVersion:     "8.2",
			RewritePreset:  "thinkphp",
			BlockSensitive: true,
			Compression:    true,
			CacheMaxAge:    "30d",
		},
	}

	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite failed: %v", err)
	}
	for _, want := range []string{
		"blog.example.com, www.blog.example.com {",
		"root * /var/www/blog.example.com/public",
		"@ypanel_blocked path /.git* /.env*",
		"rewrite @not_file /index.php?s={path}&{query}",
		"php_fastcgi ypanel-php82:9000",
		"max-age=2592000",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rendered Caddyfile to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderStaticSPASiteHTTPOff(t *testing.T) {
	st := &store.Site{
		ID:      3,
		Name:    "Docs",
		Domains: []string{"docs.local"},
		Type:    store.SiteTypeStatic,
		Enabled: true,
		TLSMode: store.TLSOff,
		Config: store.SiteConfig{
			RootDir: "docs",
			SPAMode: true,
		},
	}

	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite failed: %v", err)
	}
	if !strings.Contains(out, "http://docs.local {") {
		t.Errorf("expected http:// prefix for TLSOff, got:\n%s", out)
	}
	if !strings.Contains(out, "try_files {path} {path}/ /index.html") {
		t.Errorf("expected SPA try_files directive, got:\n%s", out)
	}
}

func TestRenderPHPSiteWithBoundStack(t *testing.T) {
	st := &store.Site{
		ID:      4,
		Name:    "My PHP Stack",
		Domains: []string{":80"},
		Type:    store.SiteTypePHP,
		Enabled: true,
		TLSMode: store.TLSOff,
		Config: store.SiteConfig{
			StackName:     "my-php",
			RootDir:       "my-php",
			PHPVersion:    "8.2",
			RewritePreset: "custom",
			CustomRewrite: "@protected path /private/*\nrespond @protected 404",
		},
	}

	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite failed: %v", err)
	}
	for _, want := range []string{
		":80 {",
		"root * /var/www/my-php",
		"php_fastcgi ypanel-php-my-php:9000",
		"respond @protected 404",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rendered Caddyfile to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRewriteUpstreamAndExtractCustomPorts(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:8080":          "host.docker.internal:8080",
		"localhost:3000":          "host.docker.internal:3000",
		"[::1]:9000":              "host.docker.internal:9000",
		"http://127.0.0.1:8080":   "http://host.docker.internal:8080",
		"https://localhost:8443":  "https://host.docker.internal:8443",
		"openlist:5244":           "openlist:5244",
		"192.168.1.10:8080":       "192.168.1.10:8080",
		"https://api.example.com": "https://api.example.com",
		"unix//run/app.sock":      "unix//run/app.sock",
	}
	for in, want := range cases {
		if got := RewriteUpstreamForContainer(in); got != want {
			t.Errorf("RewriteUpstreamForContainer(%q) = %q, want %q", in, got, want)
		}
	}

	sites := []*store.Site{
		{ID: 1, Enabled: true, Domains: []string{":80", "example.com"}},
		{ID: 2, Enabled: true, Domains: []string{":9999", "http://demo.local:8888"}},
		{ID: 3, Enabled: false, Domains: []string{":7777"}},
		{ID: 4, Enabled: true, Domains: []string{":9999", ":443", ":2019"}},
	}
	ports := ExtractCustomPorts(sites)
	if len(ports) != 2 || ports[0] != 8888 || ports[1] != 9999 {
		t.Fatalf("ExtractCustomPorts = %v, want [8888 9999]", ports)
	}
}

func TestRenderProxyAdvancedOptions(t *testing.T) {
	st := &store.Site{
		ID:      5,
		Name:    "AI Proxy",
		Domains: []string{"ai.example.com"},
		Type:    store.SiteTypeProxy,
		Enabled: true,
		TLSMode: store.TLSAuto,
		Config: store.SiteConfig{
			Upstreams:       []string{"127.0.0.1:8000"},
			PreserveHost:    true,
			MaxBodyMB:       200,
			ProxyTimeoutSec: 300,
			FlushInterval:   "-1",
			CustomHeaders:   map[string]string{"X-App": "ypanel"},
			ProxyRoutes: []store.ProxyRoute{
				{Path: "/v1/*", Upstream: "127.0.0.1:9001", StripPrefix: true},
			},
		},
	}
	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite: %v", err)
	}
	for _, want := range []string{
		"max_size 200MB",
		"handle_path /v1/* {",
		"flush_interval -1",
		`header_up X-App "ypanel"`,
		"response_header_timeout 300s",
		"reverse_proxy host.docker.internal:9001",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in rendered output:\n%s", want, out)
		}
	}
}
