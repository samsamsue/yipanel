//go:build linux

package sysinfo

import (
	"context"
	"strings"
	"testing"
)

func TestParseUFWAndSSListening(t *testing.T) {
	ufwRaw := `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere                   # SSH
[ 2] 80/tcp                     ALLOW IN    Anywhere
[ 3] 9999/tcp                   DENY IN     Anywhere                   # test
`
	var st FirewallStatus
	parseUFWStatus(ufwRaw, &st)
	if !st.Active || len(st.Rules) != 3 {
		t.Fatalf("unexpected ufw parse: active=%v rules=%+v", st.Active, st.Rules)
	}
	if st.Rules[0].ID != "1" || st.Rules[0].Comment != "SSH" || st.Rules[2].Action != "deny" {
		t.Fatalf("unexpected rule details: %+v", st.Rules)
	}

	ssRaw := `tcp LISTEN 0 4096 0.0.0.0:8090 0.0.0.0:* users:(("ypanel",pid=123,fd=7))
tcp LISTEN 0 4096 127.0.0.1:3307 0.0.0.0:* users:(("docker-proxy",pid=456,fd=4))
tcp LISTEN 0 4096 [::]:8080 [::]:* users:(("docker-proxy",pid=789,fd=5))
`
	ports := parseSSListening(ssRaw, map[int]string{8090: "YiPanel 面板"})
	if len(ports) != 3 {
		t.Fatalf("expected 3 ports, got %+v", ports)
	}
	if ports[0].Port != 3307 || ports[0].Exposed {
		t.Fatalf("3307 should be loopback-only: %+v", ports[0])
	}
	if ports[2].Port != 8090 || !ports[2].Exposed || ports[2].Label != "YiPanel 面板" {
		t.Fatalf("8090 should be exposed and labeled: %+v", ports[2])
	}
}

func TestFirewallProtectsSSHAndPanelPorts(t *testing.T) {
	err := AddFirewallRule(context.Background(), "22", "tcp", "deny", "", []int{22, 8090})
	if err == nil || !strings.Contains(err.Error(), "安全保护") {
		t.Fatalf("expected safety protection for port 22, got %v", err)
	}
	err = AddFirewallRule(context.Background(), "8080:8100", "tcp", "deny", "", []int{22, 8090})
	if err == nil || !strings.Contains(err.Error(), "安全保护") {
		t.Fatalf("expected safety protection for range covering 8090, got %v", err)
	}
}

func TestParseUFWSeparatesBlockedIPs(t *testing.T) {
	ufwRaw := `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] Anywhere                   DENY IN     119.91.236.38              # ypanel-threat-block
[ 2] Anywhere                   DENY IN     111.19.212.81              # ypanel-threat-block
[ 3] 22/tcp                     ALLOW IN    Anywhere                   # SSH
[ 4] 80/tcp                     ALLOW IN    Anywhere                   # Caddy HTTP
[ 5] Anywhere                   ALLOW IN    172.16.0.0/12              # Docker Bridge
`
	var st FirewallStatus
	parseUFWStatus(ufwRaw, &st)
	if len(st.BlockedIPs) != 2 {
		t.Fatalf("expected 2 blocked IPs separated out, got %+v", st.BlockedIPs)
	}
	if len(st.Rules) != 3 {
		t.Fatalf("expected 3 port/allow rules kept in Rules, got %+v", st.Rules)
	}
	if st.BlockedIPs[0].IP != "119.91.236.38" || st.BlockedIPs[1].IP != "111.19.212.81" {
		t.Fatalf("unexpected blocked IPs: %+v", st.BlockedIPs)
	}
}
