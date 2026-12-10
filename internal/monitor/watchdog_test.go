package monitor

import (
	"context"
	"testing"
	"time"

	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/docker"
	"ypanel/internal/sysinfo"
)

func TestWatchdogTriggersAlertsAndRespectsCooldown(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	now := time.Unix(1750000000, 0)
	w := NewWatchdog(cfg, nil, nil, nil, nil)
	w.nowFn = func() time.Time { return now }
	w.collectMetrics = func(string) sysinfo.Metrics {
		return sysinfo.Metrics{
			Supported:   true,
			Hostname:    "vps-1",
			DiskPath:    "/",
			DiskTotalGB: 50,
			DiskUsedGB:  47,
			DiskPercent: 94.0,
			MemTotalMB:  2048,
			MemUsedMB:   1900,
			MemPercent:  92.8,
		}
	}
	w.listContainers = func(context.Context) ([]docker.ContainerSummary, error) {
		return []docker.ContainerSummary{
			{ID: "c1", Name: "ypanel-php-app", Image: "php:8.2", State: "exited", Status: "Exited (137)"},
			{ID: "c2", Name: "ypanel-redis-app", Image: "redis:7", State: "exited", Status: "Exited (0)"},
		}, nil
	}
	w.listCerts = func() []caddy.CertInfo {
		return []caddy.CertInfo{
			{Domain: "expiring.example.com", Issuer: "Let's Encrypt", Source: "auto", DaysLeft: 5},
			{Domain: "healthy.example.com", Issuer: "Let's Encrypt", Source: "auto", DaysLeft: 60},
		}
	}

	// Mark redis as intentionally stopped so only php should trigger
	w.MarkIntentionalStop("ypanel-redis-app")

	w.CheckOnce(context.Background())
	st := w.Status()
	if len(st.ActiveAlerts) != 4 {
		t.Fatalf("expected 4 active alerts (disk, mem, php-down, cert), got %d: %+v", len(st.ActiveAlerts), st.ActiveAlerts)
	}
	if len(st.RecentAlerts) != 4 {
		t.Fatalf("expected 4 recent alerts, got %d", len(st.RecentAlerts))
	}

	// Running again 5 minutes later should NOT duplicate alerts (cooldown 30m)
	now = now.Add(5 * time.Minute)
	w.CheckOnce(context.Background())
	if len(w.Status().RecentAlerts) != 4 {
		t.Fatalf("expected cooldown to prevent duplicate alerts, got %d", len(w.Status().RecentAlerts))
	}

	// Running 35 minutes later should re-emit disk/mem/container alerts (3), while cert stays in 12h cooldown
	now = now.Add(35 * time.Minute)
	w.CheckOnce(context.Background())
	if len(w.Status().RecentAlerts) != 7 {
		t.Fatalf("expected 7 recent alerts after cooldown expiry (4+3), got %d", len(w.Status().RecentAlerts))
	}
}
