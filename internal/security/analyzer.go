package security

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type BlockedEntry struct {
	IP      string `json:"ip"`
	RuleID  string `json:"rule_id,omitempty"`
	Comment string `json:"comment,omitempty"`
	Backend string `json:"backend,omitempty"`
}

type AttackerIP struct {
	IP       string   `json:"ip"`
	Count    int      `json:"count"`
	Targets  []string `json:"targets,omitempty"`
	Tag      string   `json:"tag"`
	LastSeen string   `json:"last_seen,omitempty"`
	Breached bool     `json:"breached,omitempty"`
}

type CountItem struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
}

type Recommendation struct {
	Severity string `json:"severity"` // high | medium | low | ok
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Route    string `json:"route,omitempty"`
	Action   string `json:"action,omitempty"`
}

type Narrative struct {
	Mode       string   `json:"mode"`
	Badge      string   `json:"badge"`
	Headline   string   `json:"headline"`
	Paragraphs []string `json:"paragraphs"`
	ClosingTip string   `json:"closing_tip"`
}

type Posture struct {
	FirewallBackend string `json:"firewall_backend"`
	FirewallActive  bool   `json:"firewall_active"`
	TOTPEnabled     bool   `json:"totp_enabled"`
	SSHPort         int    `json:"ssh_port"`
	SSHPasswordAuth string `json:"ssh_password_auth"` // yes | no | unknown
}

type AuditSummary struct {
	PanelFailedLogins int      `json:"panel_failed_logins"`
	PanelFailedIPs    []string `json:"panel_failed_ips"`
}

type ThreatReport struct {
	GeneratedAt       int64                `json:"generated_at"`
	DemoMode          bool                 `json:"demo_mode"`
	ThreatLevel       string               `json:"threat_level"` // safe | low | elevated | high | critical
	SafetyScore       int                  `json:"safety_score"` // 0 - 100
	SourcesScanned    []string             `json:"sources_scanned"`
	SSHFailedTotal    int                  `json:"ssh_failed_total"`
	SSHUniqueIPs      int                  `json:"ssh_unique_ips"`
	SSHAcceptedTotal  int                  `json:"ssh_accepted_total"`
	SSHPasswordLogins int                  `json:"ssh_password_logins"`
	SSHKeyLogins      int                  `json:"ssh_key_logins"`
	SSHBreachSuspects []string             `json:"ssh_breach_suspects"`
	TopSSHAttackers   []AttackerIP         `json:"top_ssh_attackers"`
	TopSSHUsers       []CountItem          `json:"top_ssh_users"`
	HourlyAttacks     [24]int              `json:"hourly_attacks"`
	WebProbeTotal     int                  `json:"web_probe_total"`
	WebBlocked403     int                  `json:"web_blocked_403"`
	WebUniqueIPs      int                  `json:"web_unique_ips"`
	WebCategories     []CountItem          `json:"web_categories"`
	TopWebScanners    []AttackerIP         `json:"top_web_scanners"`
	TopWebPaths       []CountItem          `json:"top_web_paths"`
	PanelAudit        AuditSummary         `json:"panel_audit"`
	Posture           Posture              `json:"posture"`
	BlockedIPs        []BlockedEntry       `json:"blocked_ips"`
	Recommendations   []Recommendation     `json:"recommendations"`
	Narratives        map[string]Narrative `json:"narratives"`
}

type Input struct {
	CaddyLogsDir string
	Posture      Posture
	PanelAudit   AuditSummary
	BlockedIPs   []BlockedEntry
	Demo         bool
}

var (
	reFailedPass   = regexp.MustCompile(`Failed (?:password|publickey) for (?:invalid user )?(\S+) from ([0-9a-fA-F:.]+)`)
	reInvalidUser  = regexp.MustCompile(`Invalid user (\S+) from ([0-9a-fA-F:.]+)`)
	rePreauthDisc  = regexp.MustCompile(`(?:Disconnected|Connection closed) (?:from|by) (?:authenticating|invalid) user (\S+) ([0-9a-fA-F:.]+)`)
	reAcceptedAuth = regexp.MustCompile(`Accepted (password|publickey|keyboard-interactive/pam) for (\S+) from ([0-9a-fA-F:.]+)`)
	reSyslogTime   = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d{1,2}\s+(\d{2}):\d{2}:\d{2})`)
	reISOTime      = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T(\d{2}):\d{2}:\d{2})`)

	reSensitiveFile = regexp.MustCompile(`(?i)(\.env|\.git(/|$)|\.aws|\.ssh|id_rsa|backup\.sql|\.sql(\.gz)?$|\.bak$|config\.php|web\.config|\.htpasswd|docker-compose\.yml)`)
	reCMSProbe      = regexp.MustCompile(`(?i)(wp-login|wp-admin|wp-content|wp-includes|xmlrpc\.php|phpmyadmin|/pma/|adminer|joomla|drupal|dede|thinkphp|phpinfo)`)
	reRCEExploit    = regexp.MustCompile(`(?i)(\.\./|%2e%2e|/etc/passwd|eval\(|phpunit|invokefunction|call_user_func|cgi-bin|hnap1|boaform|/solr/|/actuator|jndi:|shell\.php|webshell|cmd=|/vendor/phpunit)`)
	reSQLiXSS       = regexp.MustCompile(`(?i)(union\s+select|information_schema|sleep\(\d|benchmark\(|<script|%3cscript|onerror=|alert\()`)
	reBadScannerUA  = regexp.MustCompile(`(?i)(sqlmap|nikto|nmap|masscan|zgrab|nuclei|dirbuster|gobuster|wpscan|acunetix|nessus|python-requests|go-http-client|scrapy|censys|shodan)`)
)

// Analyze runs the deterministic rule-based forensic analysis on SSH, Caddy, and Panel audit logs.
func Analyze(ctx context.Context, in Input) ThreatReport {
	if in.Demo {
		return BuildDemoReport(in.Posture)
	}

	blocked := in.BlockedIPs
	if blocked == nil {
		blocked = []BlockedEntry{}
	}

	rep := ThreatReport{
		GeneratedAt:       time.Now().Unix(),
		SourcesScanned:    []string{},
		SSHBreachSuspects: []string{},
		TopSSHAttackers:   []AttackerIP{},
		TopSSHUsers:       []CountItem{},
		WebCategories:     []CountItem{},
		TopWebScanners:    []AttackerIP{},
		TopWebPaths:       []CountItem{},
		PanelAudit:        in.PanelAudit,
		Posture:           in.Posture,
		BlockedIPs:        blocked,
		Recommendations:   []Recommendation{},
	}

	if rep.PanelAudit.PanelFailedIPs == nil {
		rep.PanelAudit.PanelFailedIPs = []string{}
	}

	// Enrich SSH posture from sshd_config
	detectSSHPosture(&rep.Posture)

	// 1. Parse SSH auth logs
	sshLines, sshSources := collectSSHLogLines(ctx)
	rep.SourcesScanned = append(rep.SourcesScanned, sshSources...)
	parseSSHLines(sshLines, &rep)

	// 2. Parse Caddy JSON access logs
	if in.CaddyLogsDir != "" {
		webSources := parseCaddyLogs(in.CaddyLogsDir, &rep)
		rep.SourcesScanned = append(rep.SourcesScanned, webSources...)
	}

	// 3. Score, threat level, recommendations & 3-tone narratives
	finalizeReport(&rep)
	return rep
}

func detectSSHPosture(p *Posture) {
	if p.SSHPort == 0 {
		p.SSHPort = 22
	}
	if p.SSHPasswordAuth == "" {
		p.SSHPasswordAuth = "unknown"
	}
	files := []string{"/etc/ssh/sshd_config"}
	if matches, err := filepath.Glob("/etc/ssh/sshd_config.d/*.conf"); err == nil {
		sort.Strings(matches)
		files = append(files, matches...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			k := strings.ToLower(fields[0])
			v := strings.ToLower(fields[1])
			if k == "port" {
				if port, err := strconv.Atoi(v); err == nil && port > 0 && port < 65536 {
					p.SSHPort = port
				}
			} else if k == "passwordauthentication" {
				if v == "no" || v == "yes" {
					p.SSHPasswordAuth = v
				}
			}
		}
	}
}

func collectSSHLogLines(ctx context.Context) ([]string, []string) {
	candidates := []string{
		"/var/log/auth.log",
		"/var/log/auth.log.1",
		"/var/log/secure",
		"/var/log/secure.1",
	}
	var lines []string
	var sources []string
	for _, path := range candidates {
		tail, ok := readTailLines(path, 3*1024*1024, 6000)
		if ok && len(tail) > 0 {
			sources = append(sources, path)
			lines = append(lines, tail...)
		}
	}
	if len(lines) == 0 {
		// Fallback to systemd journald (common on Debian 12+ minimal images without rsyslog)
		cCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cCtx, "journalctl", "-u", "ssh", "-u", "sshd", "-n", "3000", "--no-pager", "-o", "short-iso").Output()
		if err == nil && len(out) > 0 {
			sources = append(sources, "journalctl(ssh)")
			lines = strings.Split(string(out), "\n")
		}
	}
	return lines, sources
}

func readTailLines(path string, maxBytes int64, maxLines int) ([]string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return nil, false
	}
	start := int64(0)
	if fi.Size() > maxBytes {
		start = fi.Size() - maxBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, false
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	if start > 0 {
		sc.Scan() // discard partial line
	}
	out := make([]string, 0, 512)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	if len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out, true
}

func extractHourAndStamp(line string) (hour int, stamp string) {
	if m := reISOTime.FindStringSubmatch(line); len(m) == 3 {
		h, _ := strconv.Atoi(m[2])
		return h, strings.Replace(m[1], "T", " ", 1)
	}
	if m := reSyslogTime.FindStringSubmatch(line); len(m) == 3 {
		h, _ := strconv.Atoi(m[2])
		return h, m[1]
	}
	return -1, ""
}

func parseSSHLines(lines []string, rep *ThreatReport) {
	type ipRec struct {
		count    int
		users    map[string]int
		lastSeen string
	}
	attackers := map[string]*ipRec{}
	userCounts := map[string]int{}
	acceptedIPs := map[string]bool{}

	recordFail := func(user, ip, stamp string, hour int) {
		if net.ParseIP(ip) == nil {
			return
		}
		rep.SSHFailedTotal++
		if hour >= 0 && hour < 24 {
			rep.HourlyAttacks[hour]++
		}
		rec, ok := attackers[ip]
		if !ok {
			rec = &ipRec{users: map[string]int{}}
			attackers[ip] = rec
		}
		rec.count++
		if user != "" {
			rec.users[user]++
			userCounts[user]++
		}
		if stamp != "" {
			rec.lastSeen = stamp
		}
	}

	for _, line := range lines {
		if !strings.Contains(line, "sshd") && !strings.Contains(line, "Failed ") && !strings.Contains(line, "Invalid user") && !strings.Contains(line, "Accepted ") {
			continue
		}
		hour, stamp := extractHourAndStamp(line)

		if m := reAcceptedAuth.FindStringSubmatch(line); len(m) == 4 {
			rep.SSHAcceptedTotal++
			if m[1] == "publickey" {
				rep.SSHKeyLogins++
			} else {
				rep.SSHPasswordLogins++
			}
			acceptedIPs[m[3]] = true
			continue
		}
		if m := reFailedPass.FindStringSubmatch(line); len(m) == 3 {
			recordFail(m[1], m[2], stamp, hour)
			continue
		}
		if m := reInvalidUser.FindStringSubmatch(line); len(m) == 3 {
			recordFail(m[1], m[2], stamp, hour)
			continue
		}
		if m := rePreauthDisc.FindStringSubmatch(line); len(m) == 3 {
			recordFail(m[1], m[2], stamp, hour)
			continue
		}
	}

	rep.SSHUniqueIPs = len(attackers)
	top := make([]AttackerIP, 0, len(attackers))
	for ip, rec := range attackers {
		breached := acceptedIPs[ip] && rec.count >= 3
		if breached {
			rep.SSHBreachSuspects = append(rep.SSHBreachSuspects, ip)
		}
		// Top 3 targeted users for this IP
		uPairs := mapToSortedCounts(rec.users, 3)
		targets := make([]string, 0, len(uPairs))
		for _, up := range uPairs {
			targets = append(targets, up.Key)
		}
		tag := "零星试探"
		if breached {
			tag = "疑似突破成功"
		} else if rec.count >= 200 {
			tag = "高频暴力撞库"
		} else if len(rec.users) >= 5 {
			tag = "多账号字典爆破"
		} else if rec.users["root"] >= 20 {
			tag = "Root 专攻"
		} else if rec.count >= 20 {
			tag = "持续试探"
		}
		top = append(top, AttackerIP{
			IP:       ip,
			Count:    rec.count,
			Targets:  targets,
			Tag:      tag,
			LastSeen: rec.lastSeen,
			Breached: breached,
		})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Breached != top[j].Breached {
			return top[i].Breached
		}
		return top[i].Count > top[j].Count
	})
	if len(top) > 10 {
		top = top[:10]
	}
	rep.TopSSHAttackers = top
	rep.TopSSHUsers = mapToSortedCounts(userCounts, 8)
}

type caddyLogLine struct {
	TS      float64 `json:"ts"`
	Status  int     `json:"status"`
	Request struct {
		RemoteIP string              `json:"remote_ip"`
		URI      string              `json:"uri"`
		Method   string              `json:"method"`
		Headers  map[string][]string `json:"headers"`
	} `json:"request"`
}

func parseCaddyLogs(dir string, rep *ThreatReport) []string {
	files, err := filepath.Glob(filepath.Join(dir, "*.log"))
	if err != nil || len(files) == 0 {
		return nil
	}
	sort.Strings(files)

	type scanRec struct {
		count    int
		cats     map[string]bool
		paths    map[string]int
		lastSeen string
	}
	scanners := map[string]*scanRec{}
	catCounts := map[string]int{}
	pathCounts := map[string]int{}
	var scanned []string

	for _, f := range files {
		lines, ok := readTailLines(f, 2*1024*1024, 4000)
		if !ok || len(lines) == 0 {
			continue
		}
		scanned = append(scanned, filepath.Base(f))
		for _, line := range lines {
			if !strings.HasPrefix(line, "{") {
				continue
			}
			var row caddyLogLine
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				continue
			}
			uri := row.Request.URI
			if uri == "" {
				continue
			}
			ua := firstHeader(row.Request.Headers, "User-Agent")
			cat := classifyWebProbe(uri, ua, row.Status)
			if cat == "" {
				continue
			}

			clientIP := extractClientIP(row.Request.RemoteIP, row.Request.Headers)
			rep.WebProbeTotal++
			if row.Status == 403 {
				rep.WebBlocked403++
			}
			catCounts[cat]++

			shortPath := uri
			if q := strings.Index(shortPath, "?"); q > 0 {
				shortPath = shortPath[:q]
			}
			if len(shortPath) > 64 {
				shortPath = shortPath[:64] + "…"
			}
			pathCounts[shortPath]++

			if row.TS > 0 {
				t := time.Unix(int64(row.TS), 0)
				rep.HourlyAttacks[t.Hour()]++
			}

			if clientIP != "" {
				rec, ok := scanners[clientIP]
				if !ok {
					rec = &scanRec{cats: map[string]bool{}, paths: map[string]int{}}
					scanners[clientIP] = rec
				}
				rec.count++
				rec.cats[cat] = true
				rec.paths[shortPath]++
				if row.TS > 0 {
					rec.lastSeen = time.Unix(int64(row.TS), 0).Format("01-02 15:04:05")
				}
			}
		}
	}

	rep.WebUniqueIPs = len(scanners)
	catLabels := map[string]string{
		"sensitive_file": "敏感文件嗅探 (.env/.git)",
		"cms_probe":      "CMS / 后台漏洞扫描",
		"rce_exploit":    "高危 RCE / 路径穿越",
		"sqli_xss":       "SQL 注入 / XSS 试探",
		"bad_bot":        "恶意扫描器 / 403 拦截",
	}
	cats := mapToSortedCounts(catCounts, 8)
	for i := range cats {
		if lbl, ok := catLabels[cats[i].Key]; ok {
			cats[i].Label = lbl
		} else {
			cats[i].Label = cats[i].Key
		}
	}
	rep.WebCategories = cats
	rep.TopWebPaths = mapToSortedCounts(pathCounts, 8)

	top := make([]AttackerIP, 0, len(scanners))
	for ip, rec := range scanners {
		paths := mapToSortedCounts(rec.paths, 3)
		targets := make([]string, 0, len(paths))
		for _, pt := range paths {
			targets = append(targets, pt.Key)
		}
		tag := "常规探测"
		if rec.cats["rce_exploit"] || rec.cats["sqli_xss"] {
			tag = "高危漏洞利用"
		} else if rec.cats["sensitive_file"] {
			tag = "敏感文件翻找"
		} else if rec.cats["cms_probe"] {
			tag = "CMS 扫库脚本"
		} else if rec.cats["bad_bot"] {
			tag = "恶意爬虫拦截"
		}
		top = append(top, AttackerIP{
			IP:       ip,
			Count:    rec.count,
			Targets:  targets,
			Tag:      tag,
			LastSeen: rec.lastSeen,
		})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].Count > top[j].Count })
	if len(top) > 10 {
		top = top[:10]
	}
	rep.TopWebScanners = top
	return scanned
}

func classifyWebProbe(uri, ua string, status int) string {
	if reRCEExploit.MatchString(uri) {
		return "rce_exploit"
	}
	if reSQLiXSS.MatchString(uri) {
		return "sqli_xss"
	}
	if reSensitiveFile.MatchString(uri) {
		return "sensitive_file"
	}
	if reCMSProbe.MatchString(uri) {
		return "cms_probe"
	}
	if status == 403 || (status == 404 && reBadScannerUA.MatchString(ua)) {
		return "bad_bot"
	}
	return ""
}

func firstHeader(h map[string][]string, name string) string {
	for k, vals := range h {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func extractClientIP(remoteIP string, headers map[string][]string) string {
	for _, h := range []string{"Cf-Connecting-Ip", "X-Real-Ip", "X-Forwarded-For"} {
		v := firstHeader(headers, h)
		if v != "" {
			first := strings.TrimSpace(strings.Split(v, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	host := remoteIP
	if h, _, err := net.SplitHostPort(remoteIP); err == nil {
		host = h
	}
	if net.ParseIP(host) != nil {
		return host
	}
	return ""
}

func mapToSortedCounts(m map[string]int, limit int) []CountItem {
	out := make([]CountItem, 0, len(m))
	for k, v := range m {
		out = append(out, CountItem{Key: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func finalizeReport(rep *ThreatReport) {
	// 1. Determine threat level & safety score
	score := 100
	level := "safe"

	if len(rep.SSHBreachSuspects) > 0 {
		level = "critical"
		score -= 55
	} else if rep.SSHFailedTotal >= 1000 || rep.WebProbeTotal >= 500 || rep.PanelAudit.PanelFailedLogins >= 15 {
		level = "high"
		score -= 22
	} else if rep.SSHFailedTotal >= 150 || rep.WebProbeTotal >= 80 || rep.PanelAudit.PanelFailedLogins >= 5 {
		level = "elevated"
		score -= 12
	} else if rep.SSHFailedTotal > 0 || rep.WebProbeTotal > 0 || rep.PanelAudit.PanelFailedLogins > 0 {
		level = "low"
		score -= 5
	}

	// Posture deductions & actionable recommendations
	if len(rep.SSHBreachSuspects) > 0 {
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "high",
			Title:    "发现疑似爆破后成功登录的异常 IP",
			Detail:   fmt.Sprintf("IP %s 存在多次认证失败后又成功登录的记录，请立刻核查是否本人操作，如非本人请马上更换密钥/密码并排查后门。", strings.Join(rep.SSHBreachSuspects, ", ")),
			Route:    "/audit",
			Action:   "查看审计日志",
		})
	}
	if !rep.Posture.TOTPEnabled {
		score -= 12
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "medium",
			Title:    "建议开启面板二次验证 (TOTP 2FA)",
			Detail:   "即使管理员密码不慎泄露，2FA 动态口令也能阻止未授权登录。",
			Route:    "/settings/security",
			Action:   "去开启 2FA",
		})
	}
	if !rep.Posture.FirewallActive {
		score -= 10
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "medium",
			Title:    "宿主机防火墙（UFW / firewalld）当前未启用",
			Detail:   "开启防火墙后可在下方直接对高频恶意扫描 IP 执行一键封禁，拦截无用端口探测。",
			Route:    "/firewall",
			Action:   "管理防火墙",
		})
	}
	if rep.Posture.SSHPasswordAuth == "yes" {
		score -= 10
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "medium",
			Title:    "SSH 仍允许密码登录（PasswordAuthentication yes）",
			Detail:   "公网机器建议仅保留 SSH 公钥登录并关闭密码认证，可让 99% 的自动爆破脚本彻底失效。",
		})
	}
	if rep.Posture.SSHPort == 22 && rep.SSHFailedTotal >= 100 {
		score -= 5
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "low",
			Title:    "SSH 监听在默认 22 端口且扫库频繁",
			Detail:   "将 SSH 改为非标准端口或配合云安全组限制来源 IP，可减少 95% 以上的扫描噪音。",
		})
	}
	if len(rep.Recommendations) == 0 {
		rep.Recommendations = append(rep.Recommendations, Recommendation{
			Severity: "ok",
			Title:    "基础防护姿态良好",
			Detail:   "防火墙、面板 2FA 与 SSH 认证策略均已就位，继续保持定期备份与系统更新即可。",
		})
	}

	if score < 10 {
		score = 10
	}
	rep.SafetyScore = score
	rep.ThreatLevel = level
	rep.Narratives = buildAllNarratives(rep)
}

func peakHourLabel(hours [24]int) (int, int) {
	peakH, peakV := 0, 0
	for h, v := range hours {
		if v > peakV {
			peakV = v
			peakH = h
		}
	}
	return peakH, peakV
}

func joinTopKeys(items []CountItem, max int) string {
	n := len(items)
	if n > max {
		n = max
	}
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		parts = append(parts, fmt.Sprintf("%s (%d次)", items[i].Key, items[i].Count))
	}
	return strings.Join(parts, "、")
}

func buildAllNarratives(r *ThreatReport) map[string]Narrative {
	return map[string]Narrative{
		"normal":   buildNormalNarrative(r),
		"humorous": buildHumorousNarrative(r),
		"tense":    buildTenseNarrative(r),
	}
}

func buildNormalNarrative(r *ThreatReport) Narrative {
	peakH, peakV := peakHourLabel(r.HourlyAttacks)
	n := Narrative{Mode: "normal"}

	switch r.ThreatLevel {
	case "critical":
		n.Badge = "高危预警 · 发现异常成功登录"
		n.Headline = fmt.Sprintf("检测到 %d 个来源 IP 在多次失败尝试后成功登录 SSH，请立即核查。", len(r.SSHBreachSuspects))
	case "high":
		n.Badge = "高频扫描 · 全部拦截"
		n.Headline = fmt.Sprintf("近期共捕获 %d 次 SSH 暴力尝试与 %d 次 Web 漏洞探测，未发现异常成功入侵。", r.SSHFailedTotal, r.WebProbeTotal)
	case "elevated":
		n.Badge = "常规活跃试探 · 防线稳固"
		n.Headline = fmt.Sprintf("服务器正面临常规自动化脚本扫描（SSH %d 次、Web %d 次），当前防御正常。", r.SSHFailedTotal, r.WebProbeTotal)
	case "low":
		n.Badge = "低频探测 · 态势平稳"
		n.Headline = fmt.Sprintf("仅观测到零星探测记录（SSH %d 次、Web %d 次），整体运行平稳。", r.SSHFailedTotal, r.WebProbeTotal)
	default:
		n.Badge = "态势安静 · 未发现攻击记录"
		n.Headline = "当前扫描范围内未发现 SSH 暴力破解、Web 恶意扫描或面板爆破记录。"
	}

	if r.SSHFailedTotal > 0 {
		topIP := r.TopSSHAttackers[0]
		p := fmt.Sprintf("SSH 安全分析：共统计到 %d 次认证失败，来源涉及 %d 个独立 IP；最活跃来源为 %s（共 %d 次，特征：%s）。高频试探账号依次为 %s。",
			r.SSHFailedTotal, r.SSHUniqueIPs, topIP.IP, topIP.Count, topIP.Tag, joinTopKeys(r.TopSSHUsers, 4))
		if len(r.SSHBreachSuspects) == 0 {
			p += fmt.Sprintf(" 同期共记录 %d 次正常成功登录（密钥 %d 次 / 密码 %d 次），未出现暴力破解成功迹象。", r.SSHAcceptedTotal, r.SSHKeyLogins, r.SSHPasswordLogins)
		}
		n.Paragraphs = append(n.Paragraphs, p)
	} else {
		n.Paragraphs = append(n.Paragraphs, "SSH 安全分析：未在系统认证日志中检测到失败登录或暴力破解记录。")
	}

	if r.WebProbeTotal > 0 {
		topW := r.TopWebScanners[0]
		p := fmt.Sprintf("Web / Caddy 流量分析：识别出 %d 次可疑扫描与漏洞探测，来自 %d 个 IP（其中 %d 次已被直接 403 拦截）。最活跃扫描源为 %s（%d 次），高频探测路径包括 %s。",
			r.WebProbeTotal, r.WebUniqueIPs, r.WebBlocked403, topW.IP, topW.Count, joinTopKeys(r.TopWebPaths, 4))
		n.Paragraphs = append(n.Paragraphs, p)
	} else {
		n.Paragraphs = append(n.Paragraphs, "Web / Caddy 流量分析：现有站点访问日志中未发现敏感文件嗅探或漏洞探测特征。")
	}

	if peakV > 0 {
		n.Paragraphs = append(n.Paragraphs, fmt.Sprintf("时段分布与面板审计：攻击请求最集中时段为每日 %02d:00–%02d:59（峰值 %d 次）；YiPanel 面板共记录 %d 次登录失败。",
			peakH, peakH, peakV, r.PanelAudit.PanelFailedLogins))
	} else if r.PanelAudit.PanelFailedLogins > 0 {
		n.Paragraphs = append(n.Paragraphs, fmt.Sprintf("面板审计：YiPanel 近期记录 %d 次管理员登录失败，均已被限流与鉴权拦截。", r.PanelAudit.PanelFailedLogins))
	}

	if r.SafetyScore >= 85 {
		n.ClosingTip = "整体安全评分良好，保持常规巡检与定时备份即可。"
	} else {
		n.ClosingTip = "建议按下方「安全加固建议」逐项补齐防线，并对高频恶意 IP 执行封禁。"
	}
	return n
}

func buildHumorousNarrative(r *ThreatReport) Narrative {
	peakH, peakV := peakHourLabel(r.HourlyAttacks)
	n := Narrative{Mode: "humorous"}

	switch r.ThreatLevel {
	case "critical":
		n.Badge = "🚨 瓜大了！疑似有人拧开门溜进来了"
		n.Headline = fmt.Sprintf("别吃瓜了快干活！%s 这位老哥前面试错了好几把，最后居然真的登进去了——赶紧确认是不是你自己手滑！", strings.Join(r.SSHBreachSuspects, "、"))
	case "high":
		n.Badge = "🎪 22 端口大型相亲失败现场"
		n.Headline = fmt.Sprintf("咱服务器最近人气爆棚，累计接待了 %d 次“免费上门拧门把手”和 %d 次翻窗查水表——好消息是全员喜提闭门羹！", r.SSHFailedTotal, r.WebProbeTotal)
	case "elevated":
		n.Badge = "🍿 门卫边嗑瓜子边看机器人撞墙"
		n.Headline = fmt.Sprintf("外面一群自动化“网络街溜子”来回转悠了 %d 趟，可惜连门缝都没摸着，白白给咱贡献了流量日志。", r.SSHFailedTotal+r.WebProbeTotal)
	case "low":
		n.Badge = "🍵 风平浪静，偶尔有路过按错门铃的"
		n.Headline = fmt.Sprintf("总共才来了 %d 下试探，大概是路过的扫描机器人顺脚踢了一脚门，没掀出半点水花。", r.SSHFailedTotal+r.WebProbeTotal)
	default:
		n.Badge = "😴 寂寞如雪，连黑客都懒得光顾"
		n.Headline = "安全日志干净得像刚拖过的地板——别说黑客了，连一只迷路的爬虫都没来敲门。"
	}

	if r.SSHFailedTotal > 0 {
		topIP := r.TopSSHAttackers[0]
		extraUsers := ""
		if len(r.TopSSHUsers) > 1 {
			extraUsers = fmt.Sprintf("，除了雷打不动死磕 %s 之外，居然还异想天开试了 %s", r.TopSSHUsers[0].Key, joinTopKeys(r.TopSSHUsers[1:], 3))
		} else if len(r.TopSSHUsers) == 1 {
			extraUsers = fmt.Sprintf("，从头到尾认准了 %s 往死里敲", r.TopSSHUsers[0].Key)
		}
		p := fmt.Sprintf("【SSH 门口实况】共有 %d 位不速之客在 %d 端口外排队拧门把手，累计拧了 %d 下。今日“卷王”必须颁给 %s，一个人硬生生敲了 %d 次门%s。",
			r.SSHUniqueIPs, r.Posture.SSHPort, r.SSHFailedTotal, topIP.IP, topIP.Count, extraUsers)
		if len(r.SSHBreachSuspects) == 0 {
			p += " 战果如何？零突破，全员吃瘪，堪称互联网版西西弗斯。"
		}
		n.Paragraphs = append(n.Paragraphs, p)
	} else {
		n.Paragraphs = append(n.Paragraphs, "【SSH 门口实况】今天 22 端口冷冷清清，一位拧门把手的“热情网友”都没来，守门大爷差点睡着。")
	}

	if r.WebProbeTotal > 0 {
		topW := r.TopWebScanners[0]
		p := fmt.Sprintf("【Web 翻墙小剧场】网站这边也没闲着，%d 个扫描脚本翻墙进来东摸西摸了 %d 次，头号显眼包 %s 贡献了 %d 次，执着地满屋子找 %s。",
			r.WebUniqueIPs, r.WebProbeTotal, topW.IP, topW.Count, joinTopKeys(r.TopWebPaths, 3))
		if r.WebBlocked403 > 0 {
			p += fmt.Sprintf(" Caddy 门卫反手甩了 %d 张 403 红牌，主打一个客气但寸步不让。", r.WebBlocked403)
		} else {
			p += " 结果摸了一鼻子 404 灰，纯属白跑一趟。"
		}
		n.Paragraphs = append(n.Paragraphs, p)
	} else {
		n.Paragraphs = append(n.Paragraphs, "【Web 翻墙小剧场】站点日志干干净净，没抓到偷翻 `.env` 或找 WordPress 后门的糊涂虫。")
	}

	if peakV > 0 {
		n.Paragraphs = append(n.Paragraphs, fmt.Sprintf("【作息观察】这帮机器人最爱在 %02d:00 点扎堆上班（单小时冲到 %d 次），敬业程度让人汗颜；至于咱 YiPanel 面板本身，仅收到 %d 次输错密码记录。",
			peakH, peakV, r.PanelAudit.PanelFailedLogins))
	}

	if !r.Posture.TOTPEnabled || !r.Posture.FirewallActive {
		n.ClosingTip = "虽然门卫很给力，但顺手把下面的防火墙或 2FA 锁也扣上，以后吃瓜更踏实！"
	} else {
		n.ClosingTip = "锁得严严实实，泡杯茶继续看他们表演就行，真嫌吵直接点「一键封禁」送走。"
	}
	return n
}

func buildTenseNarrative(r *ThreatReport) Narrative {
	peakH, peakV := peakHourLabel(r.HourlyAttacks)
	n := Narrative{Mode: "tense"}

	switch r.ThreatLevel {
	case "critical":
		n.Badge = "☢️ DEFCON 1 · 疑似防线突破！"
		n.Headline = fmt.Sprintf("紧急警报！威胁源 %s 在多次暴力尝试后触发 SSH 成功登录，必须立即介入排查！", strings.Join(r.SSHBreachSuspects, ", "))
	case "high":
		n.Badge = "🚨 DEFCON 2 · 高强度持续猛攻"
		n.Headline = fmt.Sprintf("外围防线正承受高强度冲击：截获 %d 次 SSH 暴力撞库与 %d 次 Web 攻击载荷，请保持高度戒备！", r.SSHFailedTotal, r.WebProbeTotal)
	case "elevated":
		n.Badge = "⚠️ DEFCON 3 · 活跃敌对侦察"
		n.Headline = fmt.Sprintf("雷达锁定 %d 个活跃敌对源正在对宿主机实施多点渗透试探，建议立即核查防御配置。", r.SSHUniqueIPs+r.WebUniqueIPs)
	case "low":
		n.Badge = "🛡️ DEFCON 4 · 外围零星试探"
		n.Headline = fmt.Sprintf("边界传感器捕获 %d 次低频扫描信号，当前均处于可控范围，持续监视中。", r.SSHFailedTotal+r.WebProbeTotal)
	default:
		n.Badge = "✅ DEFCON 5 · 战区静默"
		n.Headline = "全频段雷达静默，暂未发现敌对渗透或异常认证信号，保持常规战备即可。"
	}

	if r.SSHFailedTotal > 0 {
		topIP := r.TopSSHAttackers[0]
		p := fmt.Sprintf("【SSH 防线态势】端口 %d 累计遭遇 %d 次未授权突破企图，覆盖 %d 个敌对节点。主攻威胁源 %s（%d 次冲击，研判：%s）集中火力定向打击账号 %s。",
			r.Posture.SSHPort, r.SSHFailedTotal, r.SSHUniqueIPs, topIP.IP, topIP.Count, topIP.Tag, joinTopKeys(r.TopSSHUsers, 4))
		if len(r.SSHBreachSuspects) == 0 {
			p += " 目前核心防线尚未失守，但持续暴露在高强度撞库下仍存在口令沦陷风险。"
		}
		n.Paragraphs = append(n.Paragraphs, p)
	} else {
		n.Paragraphs = append(n.Paragraphs, "【SSH 防线态势】认证通道当前未侦测到暴力破解冲击波。")
	}

	if r.WebProbeTotal > 0 {
		topW := r.TopWebScanners[0]
		p := fmt.Sprintf("【Web 应用层态势】边界反代已截获 %d 次恶意探测请求（来源 %d 个 IP，403 硬拦截 %d 次）。高危源 %s（%d 次）重点扫描 %s，意图窃取凭据或触发远程代码执行。",
			r.WebProbeTotal, r.WebUniqueIPs, r.WebBlocked403, topW.IP, topW.Count, joinTopKeys(r.TopWebPaths, 4))
		n.Paragraphs = append(n.Paragraphs, p)
	}

	if peakV > 0 {
		n.Paragraphs = append(n.Paragraphs, fmt.Sprintf("【火力窗口研判】敌对波次于 %02d:00–%02d:59 达到峰值（%d 次/小时）；面板控制面录得 %d 次失败鉴权尝试。",
			peakH, peakH, peakV, r.PanelAudit.PanelFailedLogins))
	}

	n.ClosingTip = "战术指令：立即对下方 Top 攻击源执行「一键封禁」，关闭 SSH 密码认证并确认 2FA 与 UFW 防火墙全线激活！"
	return n
}

// BuildDemoReport constructs a realistic multi-vector dataset for previewing all 3 narrative modes locally.
func BuildDemoReport(posture Posture) ThreatReport {
	if posture.SSHPort == 0 {
		posture.SSHPort = 22
	}
	if posture.SSHPasswordAuth == "" {
		posture.SSHPasswordAuth = "no"
	}
	rep := ThreatReport{
		GeneratedAt:       time.Now().Unix(),
		DemoMode:          true,
		SourcesScanned:    []string{"[演练样本] /var/log/auth.log", "[演练样本] caddy/logs/site-1.log"},
		SSHFailedTotal:    1284,
		SSHUniqueIPs:      47,
		SSHAcceptedTotal:  6,
		SSHPasswordLogins: 0,
		SSHKeyLogins:      6,
		SSHBreachSuspects: []string{},
		TopSSHAttackers: []AttackerIP{
			{IP: "185.220.101.42", Count: 318, Targets: []string{"root", "admin", "ubuntu"}, Tag: "高频暴力撞库", LastSeen: "今天 16:52:10"},
			{IP: "91.240.118.172", Count: 214, Targets: []string{"root", "postgres", "oracle"}, Tag: "高频暴力撞库", LastSeen: "今天 16:48:03"},
			{IP: "45.148.10.91", Count: 146, Targets: []string{"root", "test", "git", "pi", "deploy"}, Tag: "多账号字典爆破", LastSeen: "今天 15:21:44"},
			{IP: "194.26.135.88", Count: 92, Targets: []string{"root"}, Tag: "Root 专攻", LastSeen: "今天 14:11:09"},
			{IP: "103.149.28.19", Count: 67, Targets: []string{"admin", "minecraft", "hadoop"}, Tag: "持续试探", LastSeen: "今天 11:03:27"},
		},
		TopSSHUsers: []CountItem{
			{Key: "root", Count: 812},
			{Key: "admin", Count: 124},
			{Key: "ubuntu", Count: 78},
			{Key: "postgres", Count: 51},
			{Key: "oracle", Count: 39},
			{Key: "minecraft", Count: 18},
		},
		HourlyAttacks: [24]int{
			42, 58, 95, 168, 142, 88, 54, 31,
			22, 19, 25, 34, 41, 48, 63, 72,
			89, 64, 52, 47, 55, 69, 76, 51,
		},
		WebProbeTotal: 196,
		WebBlocked403: 64,
		WebUniqueIPs:  23,
		WebCategories: []CountItem{
			{Key: "sensitive_file", Label: "敏感文件嗅探 (.env/.git)", Count: 74},
			{Key: "cms_probe", Label: "CMS / 后台漏洞扫描", Count: 58},
			{Key: "rce_exploit", Label: "高危 RCE / 路径穿越", Count: 36},
			{Key: "bad_bot", Label: "恶意扫描器 / 403 拦截", Count: 20},
			{Key: "sqli_xss", Label: "SQL 注入 / XSS 试探", Count: 8},
		},
		TopWebScanners: []AttackerIP{
			{IP: "45.155.205.233", Count: 52, Targets: []string{"/.env", "/.git/config", "/backup.sql"}, Tag: "敏感文件翻找", LastSeen: "今天 16:40:12"},
			{IP: "167.94.138.61", Count: 38, Targets: []string{"/wp-login.php", "/xmlrpc.php", "/phpmyadmin/"}, Tag: "CMS 扫库脚本", LastSeen: "今天 16:12:05"},
			{IP: "193.142.146.35", Count: 29, Targets: []string{"/vendor/phpunit/phpunit/src/Util/PHP/eval-stdin.php", "/cgi-bin/.%2e/.%2e/etc/passwd"}, Tag: "高危漏洞利用", LastSeen: "今天 14:33:49"},
		},
		TopWebPaths: []CountItem{
			{Key: "/.env", Count: 43},
			{Key: "/wp-login.php", Count: 31},
			{Key: "/.git/config", Count: 22},
			{Key: "/phpmyadmin/", Count: 19},
			{Key: "/vendor/phpunit/phpunit/src/Util/PHP/eval-stdin.php", Count: 15},
			{Key: "/cgi-bin/.%2e/etc/passwd", Count: 11},
		},
		PanelAudit: AuditSummary{
			PanelFailedLogins: 2,
			PanelFailedIPs:    []string{"185.220.101.42"},
		},
		Posture: posture,
		BlockedIPs: []BlockedEntry{
			{IP: "185.220.101.42", RuleID: "1", Comment: "ypanel-threat-block", Backend: "ufw"},
			{IP: "45.155.205.233", RuleID: "2", Comment: "ypanel-threat-block", Backend: "ufw"},
		},
		Recommendations: []Recommendation{},
	}
	finalizeReport(&rep)
	return rep
}
