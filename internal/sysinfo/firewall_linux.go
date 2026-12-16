//go:build linux

package sysinfo

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ListeningPort struct {
	Port    int    `json:"port"`
	Proto   string `json:"proto"` // tcp | udp
	Bind    string `json:"bind"`  // 0.0.0.0 | 127.0.0.1 | ::
	Process string `json:"process"`
	Exposed bool   `json:"exposed"`
	Label   string `json:"label,omitempty"`
}

type FirewallRule struct {
	ID      string `json:"id"`
	To      string `json:"to"`
	Action  string `json:"action"` // allow | deny
	From    string `json:"from"`
	Comment string `json:"comment,omitempty"`
}

type BlockedIP struct {
	IP      string `json:"ip"`
	RuleID  string `json:"rule_id,omitempty"`
	Comment string `json:"comment,omitempty"`
	Backend string `json:"backend,omitempty"`
}

type FirewallStatus struct {
	Backend        string          `json:"backend"` // ufw | firewalld | none
	Active         bool            `json:"active"`
	DefaultIn      string          `json:"default_in,omitempty"`
	Message        string          `json:"message,omitempty"`
	Rules          []FirewallRule  `json:"rules"`
	BlockedIPs     []BlockedIP     `json:"blocked_ips"`
	ListeningPorts []ListeningPort `json:"listening_ports"`
}

var (
	portSpecRe   = regexp.MustCompile(`^(\d{1,5})(?::(\d{1,5}))?$`)
	ufwNumLineRe = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.+?)\s+(ALLOW IN|ALLOW OUT|ALLOW|DENY IN|DENY|REJECT IN|REJECT)\s+(.+)$`)
	ssProcRe     = regexp.MustCompile(`users:\(\("([^"]+)"`)
)

func InspectFirewall(ctx context.Context, portLabels map[int]string) FirewallStatus {
	st := FirewallStatus{
		Backend:        "none",
		Rules:          []FirewallRule{},
		BlockedIPs:     []BlockedIP{},
		ListeningPorts: listListeningPorts(ctx, portLabels),
	}

	if _, err := exec.LookPath("ufw"); err == nil {
		st.Backend = "ufw"
		cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, err := exec.CommandContext(cCtx, "ufw", "status", "numbered").CombinedOutput()
		cancel()
		if err == nil {
			parseUFWStatus(string(out), &st)
			return st
		}
		st.Message = "检测到 UFW，但读取状态失败（可能需要 root 权限）：" + strings.TrimSpace(string(out))
		return st
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		st.Backend = "firewalld"
		cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, err := exec.CommandContext(cCtx, "firewall-cmd", "--state").CombinedOutput()
		cancel()
		if err == nil && strings.Contains(string(out), "running") {
			st.Active = true
			pCtx, pCancel := context.WithTimeout(ctx, 5*time.Second)
			pOut, _ := exec.CommandContext(pCtx, "firewall-cmd", "--list-ports").CombinedOutput()
			pCancel()
			for _, tok := range strings.Fields(string(pOut)) {
				st.Rules = append(st.Rules, FirewallRule{
					ID:     tok,
					To:     tok,
					Action: "allow",
					From:   "Anywhere",
				})
			}
			rCtx, rCancel := context.WithTimeout(ctx, 5*time.Second)
			rOut, _ := exec.CommandContext(rCtx, "firewall-cmd", "--list-rich-rules").CombinedOutput()
			rCancel()
			parseFirewalldRichBlocks(string(rOut), &st)
			return st
		}
		st.Message = "检测到 firewalld，当前未运行"
		return st
	}

	st.Message = "宿主机未安装 UFW 或 firewalld（仍可查看实时监听端口状态）"
	return st
}

var richDropIPRe = regexp.MustCompile(`source\s+address="([^"]+)"\s+(?:drop|reject)`)

func isSpecificIPOrCIDR(raw string) bool {
	v := strings.TrimSpace(raw)
	if v == "" || strings.HasPrefix(strings.ToLower(v), "anywhere") {
		return false
	}
	if net.ParseIP(v) != nil {
		return true
	}
	if _, _, err := net.ParseCIDR(v); err == nil {
		return true
	}
	return false
}

func isBlockedIPRule(to, action, from, comment string) bool {
	if action != "deny" {
		return false
	}
	toLow := strings.ToLower(strings.TrimSpace(to))
	if (toLow == "anywhere" || toLow == "anywhere (v6)") && isSpecificIPOrCIDR(from) {
		return true
	}
	if strings.Contains(comment, "ypanel-threat-block") && isSpecificIPOrCIDR(from) {
		return true
	}
	return false
}

func parseFirewalldRichBlocks(raw string, st *FirewallStatus) {
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		if m := richDropIPRe.FindStringSubmatch(line); len(m) == 2 {
			ip := strings.TrimSpace(m[1])
			if isSpecificIPOrCIDR(ip) && !seen[ip] {
				seen[ip] = true
				st.BlockedIPs = append(st.BlockedIPs, BlockedIP{
					IP:      ip,
					Comment: "firewalld rich rule",
					Backend: "firewalld",
				})
			}
		}
	}
}

func parseUFWStatus(raw string, st *FirewallStatus) {
	seenBlocked := map[string]bool{}
	if st.BlockedIPs == nil {
		st.BlockedIPs = []BlockedIP{}
	}
	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(l), "status:") {
			st.Active = strings.Contains(strings.ToLower(l), "active") && !strings.Contains(strings.ToLower(l), "inactive")
			continue
		}
		m := ufwNumLineRe.FindStringSubmatch(l)
		if len(m) == 5 {
			action := "allow"
			if strings.HasPrefix(m[3], "DENY") || strings.HasPrefix(m[3], "REJECT") {
				action = "deny"
			}
			to := strings.TrimSpace(m[2])
			from := strings.TrimSpace(m[4])
			comment := ""
			if idx := strings.Index(from, "#"); idx >= 0 {
				comment = strings.TrimSpace(from[idx+1:])
				from = strings.TrimSpace(from[:idx])
			}
			if isBlockedIPRule(to, action, from, comment) {
				if !seenBlocked[from] {
					seenBlocked[from] = true
					st.BlockedIPs = append(st.BlockedIPs, BlockedIP{
						IP:      from,
						RuleID:  m[1],
						Comment: comment,
						Backend: "ufw",
					})
				}
				continue
			}
			st.Rules = append(st.Rules, FirewallRule{
				ID:      m[1],
				To:      to,
				Action:  action,
				From:    from,
				Comment: comment,
			})
		}
	}
}

func listListeningPorts(ctx context.Context, portLabels map[int]string) []ListeningPort {
	cCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cCtx, "ss", "-tulpnH").CombinedOutput()
	if err != nil {
		return []ListeningPort{}
	}
	return parseSSListening(string(out), portLabels)
}

func parseSSListening(raw string, portLabels map[int]string) []ListeningPort {
	seen := make(map[string]ListeningPort)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if strings.HasPrefix(proto, "tcp") {
			proto = "tcp"
		} else if strings.HasPrefix(proto, "udp") {
			proto = "udp"
		} else {
			continue
		}
		local := fields[4]
		idx := strings.LastIndex(local, ":")
		if idx < 0 {
			continue
		}
		bind := strings.Trim(local[:idx], "[]")
		if bind == "" || bind == "*" {
			bind = "0.0.0.0"
		}
		port, err := strconv.Atoi(local[idx+1:])
		if err != nil || port <= 0 {
			continue
		}
		proc := ""
		if m := ssProcRe.FindStringSubmatch(line); len(m) == 2 {
			proc = m[1]
		}
		exposed := !strings.HasPrefix(bind, "127.") && bind != "::1" && !strings.HasPrefix(bind, "127.0.0.")
		key := fmt.Sprintf("%s:%d:%s", proto, port, bind)
		if prev, ok := seen[key]; !ok || (prev.Process == "" && proc != "") {
			seen[key] = ListeningPort{
				Port:    port,
				Proto:   proto,
				Bind:    bind,
				Process: proc,
				Exposed: exposed,
				Label:   portLabels[port],
			}
		}
	}
	list := make([]ListeningPort, 0, len(seen))
	for _, v := range seen {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Port != list[j].Port {
			return list[i].Port < list[j].Port
		}
		return list[i].Proto < list[j].Proto
	})
	return list
}

func validatePortRange(portSpec string) (int, int, error) {
	m := portSpecRe.FindStringSubmatch(strings.TrimSpace(portSpec))
	if len(m) < 2 {
		return 0, 0, fmt.Errorf("无效端口格式（示例：443 或 8000:8100）")
	}
	p1, _ := strconv.Atoi(m[1])
	p2 := p1
	if m[2] != "" {
		p2, _ = strconv.Atoi(m[2])
	}
	if p1 < 1 || p1 > 65535 || p2 < p1 || p2 > 65535 {
		return 0, 0, fmt.Errorf("端口范围必须在 1-65535 之间")
	}
	return p1, p2, nil
}

// AddFirewallRule adds a port allow/deny rule via UFW or firewalld, guarding SSH and panel ports against accidental lockout.
func AddFirewallRule(ctx context.Context, portSpec, proto, action, comment string, protectedPorts []int) error {
	p1, p2, err := validatePortRange(portSpec)
	if err != nil {
		return err
	}
	proto = strings.ToLower(strings.TrimSpace(proto))
	if proto != "tcp" && proto != "udp" && proto != "any" {
		proto = "tcp"
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "allow" && action != "deny" {
		return fmt.Errorf("动作仅支持 allow 或 deny")
	}
	if action == "deny" {
		for _, pp := range protectedPorts {
			if pp >= p1 && pp <= p2 {
				return fmt.Errorf("安全保护：禁止封禁 SSH 或面板核心端口 %d，以免失联", pp)
			}
		}
	}

	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if _, err := exec.LookPath("ufw"); err == nil {
		spec := strings.TrimSpace(portSpec)
		if proto != "any" {
			spec = spec + "/" + proto
		}
		args := []string{action, spec}
		if c := strings.TrimSpace(comment); c != "" && !strings.ContainsAny(c, "\"'\r\n") {
			args = append(args, "comment", c)
		}
		if out, err := exec.CommandContext(cCtx, "ufw", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("UFW 执行失败：%s", strings.TrimSpace(string(out)))
		}
		return nil
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		if action != "allow" {
			return fmt.Errorf("firewalld 模式请通过删除放行端口规则来关闭端口")
		}
		if proto == "any" {
			proto = "tcp"
		}
		fwSpec := strings.ReplaceAll(strings.TrimSpace(portSpec), ":", "-") + "/" + proto
		if out, err := exec.CommandContext(cCtx, "firewall-cmd", "--permanent", "--add-port="+fwSpec).CombinedOutput(); err != nil {
			return fmt.Errorf("firewalld 添加失败：%s", strings.TrimSpace(string(out)))
		}
		_, _ = exec.CommandContext(cCtx, "firewall-cmd", "--reload").CombinedOutput()
		return nil
	}

	return fmt.Errorf("宿主机未检测到 UFW 或 firewalld")
}

// DeleteFirewallRule removes a rule by UFW rule number or firewalld port/proto spec.
func DeleteFirewallRule(ctx context.Context, ruleID string) error {
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return fmt.Errorf("规则 ID 不能为空")
	}
	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if _, err := exec.LookPath("ufw"); err == nil {
		num, err := strconv.Atoi(ruleID)
		if err != nil || num <= 0 {
			return fmt.Errorf("无效的 UFW 规则编号")
		}
		if out, err := exec.CommandContext(cCtx, "ufw", "--force", "delete", strconv.Itoa(num)).CombinedOutput(); err != nil {
			return fmt.Errorf("UFW 删除失败：%s", strings.TrimSpace(string(out)))
		}
		return nil
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		if !regexp.MustCompile(`^\d+(-\d+)?/(tcp|udp)$`).MatchString(ruleID) {
			return fmt.Errorf("无效的 firewalld 端口格式")
		}
		if out, err := exec.CommandContext(cCtx, "firewall-cmd", "--permanent", "--remove-port="+ruleID).CombinedOutput(); err != nil {
			return fmt.Errorf("firewalld 删除失败：%s", strings.TrimSpace(string(out)))
		}
		_, _ = exec.CommandContext(cCtx, "firewall-cmd", "--reload").CombinedOutput()
		return nil
	}

	return fmt.Errorf("宿主机未检测到 UFW 或 firewalld")
}

// SetFirewallEnabled enables or disables UFW / firewalld.
// Before enabling UFW, it automatically ensures SSH (22), HTTP/HTTPS (80/443), panel ports,
// and Docker bridge subnet (172.16.0.0/12 for host.docker.internal reverse proxies) are allowed
// so enabling the firewall never locks out SSH or breaks Caddy proxies.
func SetFirewallEnabled(ctx context.Context, enabled bool, protectedPorts []int) error {
	cCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if _, err := exec.LookPath("ufw"); err == nil {
		if !enabled {
			if out, err := exec.CommandContext(cCtx, "ufw", "--force", "disable").CombinedOutput(); err != nil {
				return fmt.Errorf("停用 UFW 失败：%s", strings.TrimSpace(string(out)))
			}
			return nil
		}
		// Pre-allow critical ports & Docker bridge before enabling UFW
		mustAllow := [][]string{
			{"allow", "22/tcp", "comment", "SSH"},
			{"allow", "80/tcp", "comment", "Caddy HTTP"},
			{"allow", "443/tcp", "comment", "Caddy HTTPS"},
			{"allow", "443/udp", "comment", "Caddy HTTP3"},
			{"allow", "from", "172.16.0.0/12", "comment", "Docker Bridge"},
		}
		for _, pp := range protectedPorts {
			if pp > 0 && pp != 22 && pp != 80 && pp != 443 {
				mustAllow = append(mustAllow, []string{"allow", fmt.Sprintf("%d/tcp", pp), "comment", "YiPanel"})
			}
		}
		for _, args := range mustAllow {
			_, _ = exec.CommandContext(cCtx, "ufw", args...).CombinedOutput()
		}
		if out, err := exec.CommandContext(cCtx, "ufw", "--force", "enable").CombinedOutput(); err != nil {
			return fmt.Errorf("启用 UFW 失败：%s", strings.TrimSpace(string(out)))
		}
		return nil
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		act := "stop"
		if enabled {
			act = "start"
		}
		if out, err := exec.CommandContext(cCtx, "systemctl", act, "firewalld").CombinedOutput(); err != nil {
			return fmt.Errorf("切换 firewalld 状态失败：%s", strings.TrimSpace(string(out)))
		}
		return nil
	}

	return fmt.Errorf("宿主机未检测到 UFW 或 firewalld")
}

// BlockIP adds an inbound deny rule for a specific remote IPv4/IPv6 address with safety guards.
func BlockIP(ctx context.Context, rawIP, callerIP, comment string) error {
	ip := net.ParseIP(strings.TrimSpace(rawIP))
	if ip == nil {
		return fmt.Errorf("无效的 IP 地址：%s", rawIP)
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return fmt.Errorf("安全保护：禁止封禁本地回环或内网地址 %s", ip.String())
	}
	if caller := net.ParseIP(strings.TrimSpace(callerIP)); caller != nil && caller.Equal(ip) {
		return fmt.Errorf("安全保护：禁止封禁你当前正在连接的管理 IP (%s)", ip.String())
	}
	comment = strings.TrimSpace(strings.NewReplacer("\"", "", "'", "", "\r", "", "\n", "").Replace(comment))
	if comment == "" {
		comment = "ypanel-threat-block"
	}

	// Avoid duplicate entries if IP is already blocked
	cur := InspectFirewall(ctx, nil)
	for _, b := range cur.BlockedIPs {
		if b.IP == ip.String() {
			return fmt.Errorf("IP %s 已在封禁黑名单中", ip.String())
		}
	}

	if _, err := exec.LookPath("ufw"); err == nil {
		cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cCtx, "ufw", "insert", "1", "deny", "from", ip.String(), "to", "any", "comment", comment).CombinedOutput()
		if err != nil {
			// Fallback without insert 1 (if ufw has no rules yet)
			cCtx2, cancel2 := context.WithTimeout(ctx, 8*time.Second)
			defer cancel2()
			out2, err2 := exec.CommandContext(cCtx2, "ufw", "deny", "from", ip.String(), "to", "any", "comment", comment).CombinedOutput()
			if err2 != nil {
				return fmt.Errorf("UFW 封禁失败: %s %s", strings.TrimSpace(string(out)), strings.TrimSpace(string(out2)))
			}
		}
		return nil
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		family := "ipv4"
		if ip.To4() == nil {
			family = "ipv6"
		}
		rule := fmt.Sprintf("rule family=%s source address=%s drop", family, ip.String())
		cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(cCtx, "firewall-cmd", "--permanent", "--add-rich-rule="+rule).CombinedOutput(); err != nil {
			return fmt.Errorf("firewalld 封禁失败: %s", strings.TrimSpace(string(out)))
		}
		rCtx, rCancel := context.WithTimeout(ctx, 8*time.Second)
		defer rCancel()
		_, _ = exec.CommandContext(rCtx, "firewall-cmd", "--reload").CombinedOutput()
		return nil
	}

	return fmt.Errorf("宿主机未安装 UFW 或 firewalld，请先在「防火墙与端口」页面安装防火墙")
}

// UnblockIP removes inbound deny rules for a specific remote IPv4/IPv6 address or CIDR.
func UnblockIP(ctx context.Context, rawIP string) error {
	target := strings.TrimSpace(rawIP)
	ip := net.ParseIP(target)
	if ip != nil {
		target = ip.String()
	} else {
		_, ipNet, err := net.ParseCIDR(target)
		if err != nil {
			return fmt.Errorf("无效的 IP 或网段：%s", rawIP)
		}
		target = ipNet.String()
	}

	if _, err := exec.LookPath("ufw"); err == nil {
		removed := false
		for i := 0; i < 6; i++ {
			cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			out, err := exec.CommandContext(cCtx, "ufw", "--force", "delete", "deny", "from", target, "to", "any").CombinedOutput()
			cancel()
			text := strings.TrimSpace(string(out))
			if err != nil || strings.Contains(strings.ToLower(text), "could not delete") || strings.Contains(strings.ToLower(text), "non-existent") {
				if !removed && err != nil {
					return fmt.Errorf("UFW 解封失败: %s", text)
				}
				break
			}
			removed = true
		}
		if !removed {
			return fmt.Errorf("未在 UFW 中找到针对 %s 的封禁规则", target)
		}
		return nil
	}

	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		family := "ipv4"
		if strings.Contains(target, ":") {
			family = "ipv6"
		}
		rule := fmt.Sprintf("rule family=%s source address=%s drop", family, target)
		cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		out, err := exec.CommandContext(cCtx, "firewall-cmd", "--permanent", "--remove-rich-rule="+rule).CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("firewalld 解封失败: %s", strings.TrimSpace(string(out)))
		}
		rCtx, rCancel := context.WithTimeout(ctx, 8*time.Second)
		_, _ = exec.CommandContext(rCtx, "firewall-cmd", "--reload").CombinedOutput()
		rCancel()
		return nil
	}

	return fmt.Errorf("宿主机未安装 UFW 或 firewalld")
}
