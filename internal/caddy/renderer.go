package caddy

import (
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"ypanel/internal/store"
)

var safeSlugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// SiteFilename returns the readable .caddy filename for a site.
func SiteFilename(st *store.Site) string {
	slug := "site"
	if len(st.Domains) > 0 {
		slug = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(st.Domains[0])), "*.")
		slug = safeSlugRe.ReplaceAllString(slug, "_")
		slug = strings.Trim(slug, "._-")
		if slug == "" {
			slug = "site"
		}
	}
	return fmt.Sprintf("site-%d-%s.caddy", st.ID, slug)
}

// SiteLogFilename returns the access log filename for a site.
func SiteLogFilename(siteID int64) string {
	return fmt.Sprintf("site-%d.log", siteID)
}

// RenderGlobalBlock builds the global Caddy options block.
func RenderGlobalBlock(acmeEmail string) string {
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString("\tadmin 0.0.0.0:2019\n")
	if strings.TrimSpace(acmeEmail) != "" {
		fmt.Fprintf(&b, "\temail %s\n", strings.TrimSpace(acmeEmail))
	}
	b.WriteString("}\n")
	return b.String()
}

// RenderMasterFile returns the on-disk Caddyfile that imports /etc/caddy/sites/*.caddy.
func RenderMasterFile(acmeEmail string) string {
	var b strings.Builder
	b.WriteString("# Managed by YiPanel — human-readable, safe even if YiPanel stops.\n\n")
	b.WriteString(RenderGlobalBlock(acmeEmail))
	b.WriteString("\nimport /etc/caddy/sites/*.caddy\n")
	return b.String()
}

// RenderCombined builds a single self-contained Caddyfile for /adapt and /load API calls.
func RenderCombined(sites []*store.Site, acmeEmail string) (string, error) {
	var b strings.Builder
	b.WriteString(RenderGlobalBlock(acmeEmail))
	for _, st := range sites {
		if !st.Enabled {
			continue
		}
		block, err := RenderSite(st)
		if err != nil {
			return "", fmt.Errorf("site %d (%s): %w", st.ID, st.Name, err)
		}
		b.WriteString("\n")
		b.WriteString(block)
	}
	return b.String(), nil
}

// RenderSite renders one site's Caddyfile block.
func RenderSite(st *store.Site) (string, error) {
	if len(st.Domains) == 0 {
		return "", fmt.Errorf("at least one domain is required")
	}

	var addrs []string
	for _, raw := range st.Domains {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		if st.TLSMode == store.TLSOff && !strings.HasPrefix(d, "http://") && !strings.HasPrefix(d, "https://") && !strings.HasPrefix(d, ":") {
			d = "http://" + d
		}
		addrs = append(addrs, d)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("valid domain is required")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Site #%d: %s (%s)\n", st.ID, st.Name, st.Type)
	fmt.Fprintf(&b, "%s {\n", strings.Join(addrs, ", "))

	// TLS configuration
	switch st.TLSMode {
	case store.TLSDNS:
		provider := strings.TrimSpace(st.Config.DNSProvider)
		if provider == "" {
			provider = "cloudflare"
		}
		b.WriteString("\ttls {\n")
		switch provider {
		case "cloudflare":
			b.WriteString("\t\tdns cloudflare {env.CF_API_TOKEN}\n")
		case "alidns":
			b.WriteString("\t\tdns alidns {\n\t\t\taccess_key_id {env.ALIYUN_ACCESS_KEY_ID}\n\t\t\taccess_key_secret {env.ALIYUN_ACCESS_KEY_SECRET}\n\t\t}\n")
		case "dnspod":
			b.WriteString("\t\tdns dnspod {env.DNSPOD_API_TOKEN}\n")
		default:
			fmt.Fprintf(&b, "\t\tdns %s\n", provider)
		}
		b.WriteString("\t}\n\n")
	case store.TLSCustom:
		certDir := fmt.Sprintf("site-%d", st.ID)
		if cn := SanitizeCertSlug(st.Config.CustomCertName); cn != "" {
			certDir = cn
		}
		certPath := fmt.Sprintf("/etc/caddy/certs/%s/fullchain.pem", certDir)
		keyPath := fmt.Sprintf("/etc/caddy/certs/%s/privkey.pem", certDir)
		fmt.Fprintf(&b, "\ttls %s %s\n\n", certPath, keyPath)
	}

	if st.Config.MaxBodyMB > 0 {
		fmt.Fprintf(&b, "\trequest_body {\n\t\tmax_size %dMB\n\t}\n\n", st.Config.MaxBodyMB)
	}

	if st.Config.Compression {
		b.WriteString("\tencode zstd gzip\n\n")
	}

	// Optional BasicAuth
	if len(st.Config.BasicAuth) > 0 {
		b.WriteString("\tbasic_auth {\n")
		for _, u := range st.Config.BasicAuth {
			if strings.TrimSpace(u.Username) != "" && strings.TrimSpace(u.PasswordHash) != "" {
				fmt.Fprintf(&b, "\t\t%s %s\n", strings.TrimSpace(u.Username), strings.TrimSpace(u.PasswordHash))
			}
		}
		b.WriteString("\t}\n\n")
	}

	// Type-specific handlers
	switch st.Type {
	case store.SiteTypeProxy:
		renderProxy(&b, st)
	case store.SiteTypeStatic:
		renderStatic(&b, st)
	case store.SiteTypePHP:
		renderPHP(&b, st)
	default:
		return "", fmt.Errorf("unsupported site type: %s", st.Type)
	}

	// Extra custom directives (escape hatch)
	if extra := strings.TrimSpace(st.ExtraCaddyfile); extra != "" {
		b.WriteString("\n\t# Custom directives\n")
		for _, line := range strings.Split(extra, "\n") {
			b.WriteString("\t" + strings.TrimRight(line, "\r") + "\n")
		}
	}

	// Per-site rotating access log
	if st.Config.AccessLog {
		fmt.Fprintf(&b, "\n\tlog {\n\t\toutput file /var/log/caddy/%s {\n\t\t\troll_size 20mb\n\t\t\troll_keep 3\n\t\t}\n\t}\n", SiteLogFilename(st.ID))
	}

	b.WriteString("}\n")
	return b.String(), nil
}

// RewriteUpstreamForContainer rewrites host-loopback targets (127.0.0.1 / localhost / [::1])
// to host.docker.internal so reverse_proxy inside the ypanel-caddy container reaches host services.
func RewriteUpstreamForContainer(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "unix/") {
		return s
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return s
		}
		host := strings.ToLower(u.Hostname())
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			if port := u.Port(); port != "" {
				u.Host = "host.docker.internal:" + port
			} else {
				u.Host = "host.docker.internal"
			}
			return u.String()
		}
		return s
	}
	host, port, err := net.SplitHostPort(s)
	if err == nil {
		lh := strings.ToLower(strings.Trim(host, "[]"))
		if lh == "127.0.0.1" || lh == "localhost" || lh == "::1" {
			return "host.docker.internal:" + port
		}
		return s
	}
	lh := strings.ToLower(strings.Trim(s, "[]"))
	if lh == "127.0.0.1" || lh == "localhost" || lh == "::1" {
		return "host.docker.internal"
	}
	return s
}

// ExtractCustomPorts returns sorted unique non-standard TCP ports (excluding 80, 443, 2019)
// declared on enabled sites (e.g. ":9999", "example.com:8443", "http://:8081").
func ExtractCustomPorts(sites []*store.Site) []int {
	seen := make(map[int]struct{})
	for _, st := range sites {
		if st == nil || !st.Enabled {
			continue
		}
		for _, raw := range st.Domains {
			d := strings.TrimSpace(raw)
			if d == "" {
				continue
			}
			// Strip optional scheme
			if idx := strings.Index(d, "://"); idx >= 0 {
				d = d[idx+3:]
			}
			// Strip optional path
			if idx := strings.IndexByte(d, '/'); idx >= 0 {
				d = d[:idx]
			}
			_, portStr, err := net.SplitHostPort(d)
			if err != nil || portStr == "" {
				continue
			}
			p, err := strconv.Atoi(portStr)
			if err != nil || p < 1 || p > 65535 {
				continue
			}
			if p == 80 || p == 443 || p == 2019 {
				continue
			}
			seen[p] = struct{}{}
		}
	}
	out := make([]int, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

func renderProxy(b *strings.Builder, st *store.Site) {
	// Path-specific proxy routes first
	for _, rt := range st.Config.ProxyRoutes {
		p := strings.TrimSpace(rt.Path)
		up := RewriteUpstreamForContainer(rt.Upstream)
		if p == "" || up == "" {
			continue
		}
		directive := "handle"
		if rt.StripPrefix {
			directive = "handle_path"
		}
		fmt.Fprintf(b, "\t%s %s {\n", directive, p)
		writeReverseProxyBlock(b, "\t\t", []string{up}, st)
		b.WriteString("\t}\n\n")
	}

	// Default upstream(s)
	var cleanUps []string
	for _, u := range st.Config.Upstreams {
		if t := RewriteUpstreamForContainer(u); t != "" {
			cleanUps = append(cleanUps, t)
		}
	}
	if len(cleanUps) == 0 {
		cleanUps = []string{"host.docker.internal:8080"}
	}
	writeReverseProxyBlock(b, "\t", cleanUps, st)
}

func writeReverseProxyBlock(b *strings.Builder, indent string, upstreams []string, st *store.Site) {
	fmt.Fprintf(b, "%sreverse_proxy %s {\n", indent, strings.Join(upstreams, " "))
	fmt.Fprintf(b, "%s\theader_up X-Real-IP {remote_host}\n", indent)
	if !st.Config.PreserveHost {
		fmt.Fprintf(b, "%s\theader_up Host {upstream_hostport}\n", indent)
	}
	if fi := strings.TrimSpace(st.Config.FlushInterval); fi != "" {
		fmt.Fprintf(b, "%s\tflush_interval %s\n", indent, fi)
	}
	if len(st.Config.CustomHeaders) > 0 {
		keys := make([]string, 0, len(st.Config.CustomHeaders))
		for k := range st.Config.CustomHeaders {
			if tk := strings.TrimSpace(k); tk != "" {
				keys = append(keys, tk)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(b, "%s\theader_up %s %q\n", indent, k, st.Config.CustomHeaders[k])
		}
	}
	if st.Config.InsecureUpstream || st.Config.ProxyTimeoutSec > 0 {
		fmt.Fprintf(b, "%s\ttransport http {\n", indent)
		if st.Config.InsecureUpstream {
			fmt.Fprintf(b, "%s\t\ttls_insecure_skip_verify\n", indent)
		}
		if st.Config.ProxyTimeoutSec > 0 {
			fmt.Fprintf(b, "%s\t\tdial_timeout 15s\n", indent)
			fmt.Fprintf(b, "%s\t\tresponse_header_timeout %ds\n", indent, st.Config.ProxyTimeoutSec)
		}
		fmt.Fprintf(b, "%s\t}\n", indent)
	}
	fmt.Fprintf(b, "%s}\n", indent)
}

func resolveContainerRoot(st *store.Site) string {
	root := strings.TrimSpace(st.Config.RootDir)
	if root == "" {
		if len(st.Domains) > 0 {
			root = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(st.Domains[0])), "*.")
			root = safeSlugRe.ReplaceAllString(root, "_")
		} else {
			root = fmt.Sprintf("site-%d", st.ID)
		}
	}
	if !strings.HasPrefix(root, "/") {
		root = path.Join("/var/www", root)
	}
	if sub := strings.Trim(strings.TrimSpace(st.Config.PublicSubdir), "/"); sub != "" {
		root = path.Join(root, sub)
	}
	return root
}

func writeSensitiveBlock(b *strings.Builder) {
	b.WriteString("\t# Security baseline: block dotfiles, secrets, and backup files\n")
	b.WriteString("\t@ypanel_blocked path /.git* /.env* /.htaccess /.user.ini *.sql *.bak *.swp\n")
	b.WriteString("\trespond @ypanel_blocked 404\n\n")
}

func renderStatic(b *strings.Builder, st *store.Site) {
	fmt.Fprintf(b, "\troot * %s\n\n", resolveContainerRoot(st))
	if st.Config.BlockSensitive {
		writeSensitiveBlock(b)
	}
	if st.Config.SPAMode {
		b.WriteString("\ttry_files {path} {path}/ /index.html\n\n")
	}
	if maxAge := strings.TrimSpace(st.Config.CacheMaxAge); maxAge != "" {
		b.WriteString("\t@ypanel_assets path *.css *.js *.png *.jpg *.jpeg *.gif *.svg *.ico *.webp *.woff2 *.ttf\n")
		fmt.Fprintf(b, "\theader @ypanel_assets Cache-Control \"public, max-age=%s\"\n\n", parseCacheSeconds(maxAge))
	}
	if st.Config.Browse {
		b.WriteString("\tfile_server browse\n")
	} else {
		b.WriteString("\tfile_server\n")
	}
}

func renderPHP(b *strings.Builder, st *store.Site) {
	fmt.Fprintf(b, "\troot * %s\n\n", resolveContainerRoot(st))
	if st.Config.BlockSensitive {
		writeSensitiveBlock(b)
	}

	phpHost := strings.TrimSpace(st.Config.PHPUpstream)
	if phpHost == "" {
		if sn := strings.TrimSpace(st.Config.StackName); sn != "" {
			phpHost = "ypanel-php-" + sn + ":9000"
		} else {
			phpVer := strings.TrimSpace(st.Config.PHPVersion)
			if phpVer == "" {
				phpVer = "8.2"
			}
			phpHost = "ypanel-php" + strings.ReplaceAll(phpVer, ".", "") + ":9000"
		}
	}

	switch strings.ToLower(strings.TrimSpace(st.Config.RewritePreset)) {
	case "thinkphp":
		b.WriteString("\t# ThinkPHP rewrite\n")
		b.WriteString("\t@not_file not file\n")
		b.WriteString("\trewrite @not_file /index.php?s={path}&{query}\n\n")
	case "wordpress":
		b.WriteString("\t# WordPress rewrite\n")
		b.WriteString("\ttry_files {path} {path}/ /index.php?{query}\n\n")
	case "custom":
		if cr := strings.TrimSpace(st.Config.CustomRewrite); cr != "" {
			b.WriteString("\t# Custom rewrite\n")
			for _, line := range strings.Split(cr, "\n") {
				b.WriteString("\t" + strings.TrimRight(line, "\r") + "\n")
			}
			b.WriteString("\n")
		}
	}

	if maxAge := strings.TrimSpace(st.Config.CacheMaxAge); maxAge != "" {
		b.WriteString("\t@ypanel_assets path *.css *.js *.png *.jpg *.jpeg *.gif *.svg *.ico *.webp *.woff2 *.ttf\n")
		fmt.Fprintf(b, "\theader @ypanel_assets Cache-Control \"public, max-age=%s\"\n\n", parseCacheSeconds(maxAge))
	}

	fmt.Fprintf(b, "\tphp_fastcgi %s\n", phpHost)
	b.WriteString("\tfile_server\n")
}

func parseCacheSeconds(spec string) string {
	s := strings.ToLower(strings.TrimSpace(spec))
	switch s {
	case "1h":
		return "3600"
	case "12h":
		return "43200"
	case "1d":
		return "86400"
	case "7d":
		return "604800"
	case "30d":
		return "2592000"
	case "1y":
		return "31536000"
	default:
		return "604800"
	}
}

// SanitizeCertSlug normalizes a custom certificate directory slug safely without path traversal.
func SanitizeCertSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "*.")
	s = safeSlugRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "._-")
	if s == "" || s == "." || s == ".." || strings.Contains(s, "..") {
		return ""
	}
	return s
}

// RenderPanelSite renders a dedicated HTTPS reverse-proxy Caddyfile block for YiPanel itself.
func RenderPanelSite(panelDomain, listenAddr string) (string, error) {
	dom := strings.TrimSpace(panelDomain)
	if dom == "" {
		return "", nil
	}
	if strings.ContainsAny(dom, " \t\r\n/{}") || strings.Contains(dom, "://") {
		return "", fmt.Errorf("无效的面板域名：%s（只需填写域名，勿包含 http:// 或路径）", dom)
	}
	port := "8090"
	if _, p, err := net.SplitHostPort(strings.TrimSpace(listenAddr)); err == nil && p != "" {
		port = p
	}
	var b strings.Builder
	b.WriteString("# YiPanel Panel HTTPS Proxy (auto-managed)\n")
	fmt.Fprintf(&b, "%s {\n", dom)
	b.WriteString("\tencode zstd gzip\n")
	b.WriteString("\theader {\n")
	b.WriteString("\t\t-Server\n")
	b.WriteString("\t\tX-Content-Type-Options \"nosniff\"\n")
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\treverse_proxy host.docker.internal:%s {\n", port)
	b.WriteString("\t\tflush_interval -1\n")
	b.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
	b.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return b.String(), nil
}
