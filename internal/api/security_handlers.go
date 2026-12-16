package api

import (
	"net/http"
	"strings"

	"ypanel/internal/auth"
	"ypanel/internal/security"
	"ypanel/internal/sysinfo"
)

func (s *Server) handleSecurityThreats(w http.ResponseWriter, r *http.Request) {
	demo := r.URL.Query().Get("demo") == "1" || strings.EqualFold(r.URL.Query().Get("demo"), "true")

	// Summarize recent panel failed logins from audit log
	audits, _ := s.store.ListAudits(300)
	ipSet := map[string]bool{}
	panelFails := 0
	for _, a := range audits {
		if (a.Action == "auth.login" || a.Action == "auth.2fa") && a.Status == "fail" {
			panelFails++
			if a.IP != "" {
				ipSet[a.IP] = true
			}
		}
	}
	failIPs := make([]string, 0, len(ipSet))
	for ip := range ipSet {
		failIPs = append(failIPs, ip)
	}

	fw := sysinfo.InspectFirewall(r.Context(), nil)
	blocked := make([]security.BlockedEntry, 0, len(fw.BlockedIPs))
	for _, b := range fw.BlockedIPs {
		blocked = append(blocked, security.BlockedEntry{
			IP:      b.IP,
			RuleID:  b.RuleID,
			Comment: b.Comment,
			Backend: b.Backend,
		})
	}

	report := security.Analyze(r.Context(), security.Input{
		CaddyLogsDir: s.cfg.CaddyLogsDir(),
		Demo:         demo,
		BlockedIPs:   blocked,
		Posture: security.Posture{
			FirewallBackend: fw.Backend,
			FirewallActive:  fw.Active,
			TOTPEnabled:     s.is2FAEnabled(),
		},
		PanelAudit: security.AuditSummary{
			PanelFailedLogins: panelFails,
			PanelFailedIPs:    failIPs,
		},
	})
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleFirewallBlockIP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP      string `json:"ip"`
		Comment string `json:"comment"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	callerIP := auth.ClientIP(r)
	if err := sysinfo.BlockIP(r.Context(), body.IP, callerIP, body.Comment); err != nil {
		s.store.AddAudit("firewall.block_ip", body.IP, "fail", err.Error(), callerIP)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("firewall.block_ip", body.IP, "ok", "封禁恶意来源 IP", callerIP)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ip": strings.TrimSpace(body.IP)})
}

func (s *Server) handleFirewallUnblockIP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP string `json:"ip"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	callerIP := auth.ClientIP(r)
	if err := sysinfo.UnblockIP(r.Context(), body.IP); err != nil {
		s.store.AddAudit("firewall.unblock_ip", body.IP, "fail", err.Error(), callerIP)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("firewall.unblock_ip", body.IP, "ok", "解封来源 IP", callerIP)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ip": strings.TrimSpace(body.IP)})
}
