package monitor

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/docker"
	"ypanel/internal/notify"
	"ypanel/internal/store"
	"ypanel/internal/sysinfo"
)

type Config struct {
	Enabled         bool `json:"enabled"`
	DiskThreshold   int  `json:"disk_threshold"`    // % (default 90)
	MemThreshold    int  `json:"mem_threshold"`     // % (default 90)
	CertWarnDays    int  `json:"cert_warn_days"`    // days (default 14)
	WatchContainers bool `json:"watch_containers"`  // alert when previously running ypanel-* containers stop unexpectedly
	CooldownMinutes int  `json:"cooldown_minutes"`  // suppress duplicate alerts per key (default 30)
}

type AlertRecord struct {
	Key     string `json:"key"`
	Event   string `json:"event"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Time    int64  `json:"time"`
}

type Status struct {
	Config       Config        `json:"config"`
	LastCheckAt  int64         `json:"last_check_at"`
	ActiveAlerts []AlertRecord `json:"active_alerts"`
	RecentAlerts []AlertRecord `json:"recent_alerts"`
}

type Watchdog struct {
	cfg      *config.Config
	store    *store.Store
	docker   *docker.Client
	caddy    *caddy.Manager
	notifier *notify.Dispatcher

	mu          sync.Mutex
	lastAlert   map[string]time.Time
	seenRunning map[string]bool
	ignoredStop map[string]bool
	lastCheckAt int64
	active      map[string]AlertRecord
	recent      []AlertRecord
	stopCh      chan struct{}
	stopped     bool

	// Hooks for deterministic unit testing
	collectMetrics func(string) sysinfo.Metrics
	listContainers func(context.Context) ([]docker.ContainerSummary, error)
	listCerts      func() []caddy.CertInfo
	nowFn          func() time.Time
}

func NewWatchdog(cfg *config.Config, st *store.Store, dc *docker.Client, cm *caddy.Manager, nt *notify.Dispatcher) *Watchdog {
	w := &Watchdog{
		cfg:         cfg,
		store:       st,
		docker:      dc,
		caddy:       cm,
		notifier:    nt,
		lastAlert:   make(map[string]time.Time),
		seenRunning: make(map[string]bool),
		ignoredStop: make(map[string]bool),
		active:      make(map[string]AlertRecord),
		stopCh:      make(chan struct{}),
		nowFn:       time.Now,
	}
	w.collectMetrics = sysinfo.Collect
	w.listContainers = func(ctx context.Context) ([]docker.ContainerSummary, error) {
		if dc == nil {
			return nil, nil
		}
		return dc.ListContainers(ctx)
	}
	w.listCerts = func() []caddy.CertInfo {
		if cm == nil {
			return nil
		}
		return cm.ListCerts()
	}
	return w
}

func (w *Watchdog) LoadConfig() Config {
	c := Config{
		Enabled:         true,
		DiskThreshold:   90,
		MemThreshold:    90,
		CertWarnDays:    14,
		WatchContainers: true,
		CooldownMinutes: 30,
	}
	if w.store == nil {
		return c
	}
	all, err := w.store.GetAllSettings()
	if err != nil {
		return c
	}
	if v, ok := all["monitor_enabled"]; ok && v != "" {
		c.Enabled = v != "false" && v != "0"
	}
	if v, err := strconv.Atoi(all["monitor_disk_threshold"]); err == nil && v >= 50 && v <= 99 {
		c.DiskThreshold = v
	}
	if v, err := strconv.Atoi(all["monitor_mem_threshold"]); err == nil && v >= 50 && v <= 99 {
		c.MemThreshold = v
	}
	if v, err := strconv.Atoi(all["monitor_cert_warn_days"]); err == nil && v >= 1 && v <= 90 {
		c.CertWarnDays = v
	}
	if v, ok := all["monitor_watch_containers"]; ok && v != "" {
		c.WatchContainers = v != "false" && v != "0"
	}
	if v, err := strconv.Atoi(all["monitor_cooldown_minutes"]); err == nil && v >= 1 && v <= 1440 {
		c.CooldownMinutes = v
	}
	return c
}

func (w *Watchdog) SaveConfig(c Config) error {
	if c.DiskThreshold < 50 || c.DiskThreshold > 99 {
		c.DiskThreshold = 90
	}
	if c.MemThreshold < 50 || c.MemThreshold > 99 {
		c.MemThreshold = 90
	}
	if c.CertWarnDays < 1 || c.CertWarnDays > 90 {
		c.CertWarnDays = 14
	}
	if c.CooldownMinutes < 1 || c.CooldownMinutes > 1440 {
		c.CooldownMinutes = 30
	}
	pairs := map[string]string{
		"monitor_enabled":          strconv.FormatBool(c.Enabled),
		"monitor_disk_threshold":   strconv.Itoa(c.DiskThreshold),
		"monitor_mem_threshold":    strconv.Itoa(c.MemThreshold),
		"monitor_cert_warn_days":   strconv.Itoa(c.CertWarnDays),
		"monitor_watch_containers": strconv.FormatBool(c.WatchContainers),
		"monitor_cooldown_minutes": strconv.Itoa(c.CooldownMinutes),
	}
	for k, v := range pairs {
		if err := w.store.SetSetting(k, v); err != nil {
			return err
		}
	}
	return nil
}

// MarkIntentionalStop suppresses container-down alerts briefly when the user manually stops/restarts a container.
func (w *Watchdog) MarkIntentionalStop(containerNameOrID string) {
	if w == nil || strings.TrimSpace(containerNameOrID) == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ignoredStop[strings.TrimPrefix(strings.TrimSpace(containerNameOrID), "/")] = true
}

func (w *Watchdog) Start() {
	go func() {
		// Initial delayed check so containers settle after boot
		select {
		case <-time.After(12 * time.Second):
			w.CheckOnce(context.Background())
		case <-w.stopCh:
			return
		}
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				w.CheckOnce(context.Background())
			case <-w.stopCh:
				return
			}
		}
	}()
}

func (w *Watchdog) Stop() {
	w.mu.Lock()
	if !w.stopped {
		w.stopped = true
		close(w.stopCh)
	}
	w.mu.Unlock()
}

func (w *Watchdog) Status() Status {
	cfg := w.LoadConfig()
	w.mu.Lock()
	defer w.mu.Unlock()
	active := make([]AlertRecord, 0, len(w.active))
	for _, a := range w.active {
		active = append(active, a)
	}
	recent := append([]AlertRecord(nil), w.recent...)
	return Status{
		Config:       cfg,
		LastCheckAt:  w.lastCheckAt,
		ActiveAlerts: active,
		RecentAlerts: recent,
	}
}

// CheckOnce runs one full pass over host metrics, containers, and TLS certificates.
func (w *Watchdog) CheckOnce(ctx context.Context) {
	cfg := w.LoadConfig()
	now := w.nowFn()

	w.mu.Lock()
	w.lastCheckAt = now.Unix()
	w.mu.Unlock()

	if !cfg.Enabled {
		w.mu.Lock()
		w.active = make(map[string]AlertRecord)
		w.mu.Unlock()
		return
	}

	nextActive := make(map[string]AlertRecord)
	cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute

	// 1. Host disk & memory check
	m := w.collectMetrics(w.cfg.DataDir)
	if m.Supported {
		if m.DiskTotalGB > 0 && m.DiskPercent >= float64(cfg.DiskThreshold) {
			rec := AlertRecord{
				Key:     "system.disk_high",
				Event:   notify.EventSystemDiskHigh,
				Title:   fmt.Sprintf("宿主机磁盘告警：使用率 %.1f%%", m.DiskPercent),
				Message: fmt.Sprintf("挂载点 %s 已用 %.1f GB / %.1f GB（超过阈值 %d%%），请及时清理日志或镜像。", m.DiskPath, m.DiskUsedGB, m.DiskTotalGB, cfg.DiskThreshold),
				Time:    now.Unix(),
			}
			nextActive[rec.Key] = rec
			w.emitWithCooldown(rec, m.DiskPath, cooldown, now)
		}
		if m.MemTotalMB > 0 && m.MemPercent >= float64(cfg.MemThreshold) {
			rec := AlertRecord{
				Key:     "system.mem_high",
				Event:   notify.EventSystemMemHigh,
				Title:   fmt.Sprintf("宿主机内存告警：使用率 %.1f%%", m.MemPercent),
				Message: fmt.Sprintf("宿主机内存已用 %d MB / %d MB（超过阈值 %d%%），请排查高内存容器以防 OOM。", m.MemUsedMB, m.MemTotalMB, cfg.MemThreshold),
				Time:    now.Unix(),
			}
			nextActive[rec.Key] = rec
			w.emitWithCooldown(rec, m.Hostname, cooldown, now)
		}
	}

	// 2. Managed container unexpected stop / crash check
	if cfg.WatchContainers {
		cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ctrs, err := w.listContainers(cCtx)
		cancel()
		if err == nil {
			w.mu.Lock()
			for _, c := range ctrs {
				name := strings.TrimPrefix(strings.TrimSpace(c.Name), "/")
				if name == "" {
					continue
				}
				state := strings.ToLower(strings.TrimSpace(c.State))
				if state == "running" {
					w.seenRunning[name] = true
					delete(w.ignoredStop, name)
					delete(w.ignoredStop, c.ID)
					continue
				}
				// Ignore containers intentionally stopped by the user until they start again
				if w.ignoredStop[name] || w.ignoredStop[c.ID] {
					continue
				}
				isManaged := strings.HasPrefix(name, "ypanel-")
				wasRunning := w.seenRunning[name]
				if (isManaged || wasRunning) && (state == "exited" || state == "dead" || state == "restarting") {
					key := "container.down:" + name
					rec := AlertRecord{
						Key:     key,
						Event:   notify.EventContainerDown,
						Title:   fmt.Sprintf("容器异常停止：%s", name),
						Message: fmt.Sprintf("容器 %s（镜像 %s）当前状态为 %s（%s），请检查容器日志。", name, c.Image, state, c.Status),
						Time:    now.Unix(),
					}
					nextActive[key] = rec
					w.mu.Unlock()
					w.emitWithCooldown(rec, name, cooldown, now)
					w.mu.Lock()
				}
			}
			w.mu.Unlock()
		}
	}

	// 3. TLS certificate expiry check
	certs := w.listCerts()
	for _, ct := range certs {
		if ct.DaysLeft <= cfg.CertWarnDays {
			key := "cert.expiring:" + ct.Domain
			var title, msg string
			if ct.DaysLeft < 0 {
				title = fmt.Sprintf("SSL 证书已过期：%s", ct.Domain)
				msg = fmt.Sprintf("域名 %s 的证书（来源：%s，颁发者：%s）已过期 %d 天，请立即续签或更换！", ct.Domain, ct.Source, ct.Issuer, -ct.DaysLeft)
			} else {
				title = fmt.Sprintf("SSL 证书即将到期：%s（剩余 %d 天）", ct.Domain, ct.DaysLeft)
				msg = fmt.Sprintf("域名 %s 的证书（来源：%s，颁发者：%s）将在 %d 天后到期（预警阈值 %d 天），请留意自动续签状态。", ct.Domain, ct.Source, ct.Issuer, ct.DaysLeft, cfg.CertWarnDays)
			}
			rec := AlertRecord{
				Key:     key,
				Event:   notify.EventCertExpiring,
				Title:   title,
				Message: msg,
				Time:    now.Unix(),
			}
			nextActive[key] = rec
			// Cert alerts use at least 12h cooldown so they don't ping every 30 min
			certCooldown := cooldown
			if certCooldown < 12*time.Hour {
				certCooldown = 12 * time.Hour
			}
			w.emitWithCooldown(rec, ct.Domain, certCooldown, now)
		}
	}

	w.mu.Lock()
	w.active = nextActive
	w.mu.Unlock()
}

func (w *Watchdog) emitWithCooldown(rec AlertRecord, target string, cooldown time.Duration, now time.Time) {
	w.mu.Lock()
	if prev, ok := w.lastAlert[rec.Key]; ok && now.Sub(prev) < cooldown {
		w.mu.Unlock()
		return
	}
	w.lastAlert[rec.Key] = now
	w.recent = append([]AlertRecord{rec}, w.recent...)
	if len(w.recent) > 30 {
		w.recent = w.recent[:30]
	}
	w.mu.Unlock()

	if w.notifier != nil {
		w.notifier.Emit(notify.Event{
			Type:    rec.Event,
			Level:   notify.LevelError,
			Title:   rec.Title,
			Target:  target,
			Message: rec.Message,
			Time:    now,
		})
	}
}
