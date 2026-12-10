package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"ypanel/internal/config"
)

const NetworkName = "ypanel-net"

// Client is a zero-bloat Docker Engine REST client speaking over unix socket.
type Client struct {
	cfg        *config.Config
	httpClient *http.Client
	socketPath string
}

type HostInfo struct {
	Available  bool   `json:"available"`
	Version    string `json:"version,omitempty"`
	CPUs       int    `json:"cpus"`
	MemTotalMB int64  `json:"mem_total_mb"`
	Containers int    `json:"containers"`
	Running    int    `json:"running"`
	Error      string `json:"error,omitempty"`
}

type ContainerSummary struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	State   string   `json:"state"`
	Status  string   `json:"status"`
	Ports   []string `json:"ports"`
	Network []string `json:"networks"`
}

type RuntimeStatus struct {
	Name        string `json:"name"`
	Container   string `json:"container"`
	Image       string `json:"image"`
	Version     string `json:"version"`
	Running     bool   `json:"running"`
	Exists      bool   `json:"exists"`
	Status      string `json:"status"`
	MemLimitMB  int64  `json:"mem_limit_mb"`
	MaxChildren int    `json:"max_children,omitempty"`
}

func NewClient(cfg *config.Config) *Client {
	sock := cfg.DockerSocket
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if runtime.GOOS == "windows" && strings.HasPrefix(sock, "/") {
				return nil, fmt.Errorf("docker unix socket %s unavailable on windows", sock)
			}
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}
	return &Client{
		cfg:        cfg,
		socketPath: sock,
		httpClient: &http.Client{Transport: tr, Timeout: 30 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	return resp.StatusCode, data, err
}

func (c *Client) Info(ctx context.Context) HostInfo {
	code, data, err := c.do(ctx, http.MethodGet, "/info", nil)
	if err != nil || code != http.StatusOK {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		} else {
			errMsg = fmt.Sprintf("HTTP %d", code)
		}
		return HostInfo{Available: false, Error: errMsg}
	}
	var raw struct {
		ServerVersion     string `json:"ServerVersion"`
		NCPU              int    `json:"NCPU"`
		MemTotal          int64  `json:"MemTotal"`
		Containers        int    `json:"Containers"`
		ContainersRunning int    `json:"ContainersRunning"`
	}
	_ = json.Unmarshal(data, &raw)
	return HostInfo{
		Available:  true,
		Version:    raw.ServerVersion,
		CPUs:       raw.NCPU,
		MemTotalMB: raw.MemTotal / (1024 * 1024),
		Containers: raw.Containers,
		Running:    raw.ContainersRunning,
	}
}

func (c *Client) ListContainers(ctx context.Context) ([]ContainerSummary, error) {
	code, data, err := c.do(ctx, http.MethodGet, "/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("docker list containers failed: HTTP %d", code)
	}

	var raw []struct {
		ID      string   `json:"Id"`
		Names   []string `json:"Names"`
		Image   string   `json:"Image"`
		State   string   `json:"State"`
		Status  string   `json:"Status"`
		Ports   []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
		NetworkSettings struct {
			Networks map[string]any `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	out := make([]ContainerSummary, 0, len(raw))
	for _, r := range raw {
		name := ""
		if len(r.Names) > 0 {
			name = strings.TrimPrefix(r.Names[0], "/")
		}
		portSet := make(map[string]struct{})
		for _, p := range r.Ports {
			if p.PublicPort > 0 {
				portSet[fmt.Sprintf("%d->%d/%s", p.PublicPort, p.PrivatePort, p.Type)] = struct{}{}
			} else if p.PrivatePort > 0 {
				portSet[fmt.Sprintf("%d/%s", p.PrivatePort, p.Type)] = struct{}{}
			}
		}
		ports := make([]string, 0, len(portSet))
		for p := range portSet {
			ports = append(ports, p)
		}
		sort.Strings(ports)

		nets := make([]string, 0, len(r.NetworkSettings.Networks))
		for n := range r.NetworkSettings.Networks {
			nets = append(nets, n)
		}
		sort.Strings(nets)

		shortID := r.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		out = append(out, ContainerSummary{
			ID:      shortID,
			Name:    name,
			Image:   r.Image,
			State:   r.State,
			Status:  r.Status,
			Ports:   ports,
			Network: nets,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// EnsureNetwork creates ypanel-net bridge network if missing.
func (c *Client) EnsureNetwork(ctx context.Context) error {
	code, _, err := c.do(ctx, http.MethodGet, "/networks/"+NetworkName, nil)
	if err == nil && code == http.StatusOK {
		return nil
	}
	code, data, err := c.do(ctx, http.MethodPost, "/networks/create", map[string]any{
		"Name":   NetworkName,
		"Driver": "bridge",
	})
	if err != nil {
		return err
	}
	if code != http.StatusCreated && code != http.StatusOK {
		return fmt.Errorf("create network %s failed (%d): %s", NetworkName, code, string(data))
	}
	return nil
}

func (c *Client) PullImage(ctx context.Context, image string) error {
	longCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	pullClient := &http.Client{Transport: c.httpClient.Transport, Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(longCtx, http.MethodPost, "http://docker/images/create?fromImage="+url.QueryEscape(image), nil)
	if err != nil {
		return err
	}
	resp, err := pullClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("pull image %s failed: HTTP %d", image, resp.StatusCode)
	}
	return nil
}

func (c *Client) StartContainer(ctx context.Context, name string) error {
	code, data, err := c.do(ctx, http.MethodPost, "/containers/"+name+"/start", nil)
	if err != nil {
		return err
	}
	if code != http.StatusNoContent && code != http.StatusNotModified {
		return fmt.Errorf("start %s failed (%d): %s", name, code, string(data))
	}
	return nil
}

func (c *Client) RestartContainer(ctx context.Context, name string) error {
	code, data, err := c.do(ctx, http.MethodPost, "/containers/"+name+"/restart", nil)
	if err != nil {
		return err
	}
	if code != http.StatusNoContent {
		return fmt.Errorf("restart %s failed (%d): %s", name, code, string(data))
	}
	return nil
}

func (c *Client) StopContainer(ctx context.Context, idOrName string) error {
	code, data, err := c.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(idOrName)+"/stop?t=10", nil)
	if err != nil {
		return err
	}
	if code != http.StatusNoContent && code != http.StatusNotModified {
		return fmt.Errorf("stop %s failed (%d): %s", idOrName, code, string(data))
	}
	return nil
}

func (c *Client) RemoveContainer(ctx context.Context, idOrName string, force bool) error {
	q := ""
	if force {
		q = "?force=1"
	}
	code, data, err := c.do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(idOrName)+q, nil)
	if err != nil {
		return err
	}
	if code != http.StatusNoContent && code != http.StatusOK {
		return fmt.Errorf("remove %s failed (%d): %s", idOrName, code, string(data))
	}
	return nil
}

func (c *Client) StreamContainerLogs(ctx context.Context, idOrName string, tail string, out chan<- string) {
	defer close(out)
	if strings.TrimSpace(tail) == "" {
		tail = "150"
	}
	cmd := exec.CommandContext(ctx, "docker", "logs", "-f", "--tail", tail, idOrName)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		out <- "无法读取容器日志: " + err.Error()
		_ = pw.Close()
		_ = pr.Close()
		return
	}
	go func() {
		<-ctx.Done()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		select {
		case out <- sc.Text():
		case <-ctx.Done():
			break
		}
	}
	_ = cmd.Wait()
	_ = pw.Close()
	_ = pr.Close()
}

// CalcSafePHPChildren computes safe pm.max_children using ~22% of host RAM, bounded [6, 40].
func CalcSafePHPChildren(memTotalMB int64) (maxChildren, startServers, minSpare, maxSpare int) {
	if memTotalMB <= 0 {
		memTotalMB = 2048
	}
	maxChildren = int((memTotalMB * 22 / 100) / 30)
	if maxChildren < 6 {
		maxChildren = 6
	}
	if maxChildren > 40 {
		maxChildren = 40
	}
	startServers = max(2, maxChildren/5)
	minSpare = max(2, maxChildren/8)
	maxSpare = max(minSpare+2, maxChildren/3)
	return
}

// GetRuntimes returns live status for Caddy and managed PHP-FPM runtimes.
func (c *Client) GetRuntimes(ctx context.Context) []RuntimeStatus {
	info := c.Info(ctx)
	maxChildren, _, _, _ := CalcSafePHPChildren(info.MemTotalMB)

	targets := []RuntimeStatus{
		{Name: "Caddy 反代引擎", Container: "ypanel-caddy", Image: "caddy:2-alpine", Version: "2", MemLimitMB: 256},
		{Name: "PHP 8.2 运行时", Container: "ypanel-php82", Image: "php:8.2-fpm-alpine", Version: "8.2", MemLimitMB: 512, MaxChildren: maxChildren},
		{Name: "PHP 8.3 运行时", Container: "ypanel-php83", Image: "php:8.3-fpm-alpine", Version: "8.3", MemLimitMB: 512, MaxChildren: maxChildren},
	}

	containers, err := c.ListContainers(ctx)
	if err != nil {
		for i := range targets {
			targets[i].Status = "Docker 不可达"
		}
		return targets
	}
	byName := make(map[string]ContainerSummary, len(containers))
	for _, ct := range containers {
		byName[ct.Name] = ct
	}
	for i := range targets {
		if ct, ok := byName[targets[i].Container]; ok {
			targets[i].Exists = true
			targets[i].Running = ct.State == "running"
			targets[i].Status = ct.Status
			targets[i].Image = ct.Image
		} else {
			targets[i].Status = "未创建"
		}
	}
	return targets
}

// EnsureCaddy creates/starts the managed ypanel-caddy container with safe defaults & log rotation.
func (c *Client) EnsureCaddy(ctx context.Context, image string, envVars []string) error {
	return c.EnsureCaddyOpts(ctx, image, envVars, false)
}

// EnsureCaddyOpts creates/starts ypanel-caddy, optionally recreating it to pick up new DNS image/env vars.
func (c *Client) EnsureCaddyOpts(ctx context.Context, image string, envVars []string, recreate bool) error {
	return c.EnsureCaddyWithPorts(ctx, image, envVars, nil, recreate)
}

func (c *Client) filterExtraPorts(ports []int) []int {
	httpHostPort, _ := strconv.Atoi(defaultPort(c.cfg.CaddyHTTPPort, "80"))
	httpsHostPort, _ := strconv.Atoi(defaultPort(c.cfg.CaddyHTTPSPort, "443"))
	seen := map[int]struct{}{}
	var out []int
	for _, p := range ports {
		if p < 1 || p > 65535 || p == 80 || p == 443 || p == 2019 || p == httpHostPort || p == httpsHostPort {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

// CaddyNeedsPortSync reports whether ypanel-caddy exists and its mapped extra TCP ports differ from wantPorts.
func (c *Client) CaddyNeedsPortSync(ctx context.Context, wantPorts []int) (exists bool, needsSync bool) {
	code, data, err := c.do(ctx, http.MethodGet, "/containers/ypanel-caddy/json", nil)
	if err != nil || code != http.StatusOK {
		return false, false
	}
	var inspect struct {
		HostConfig struct {
			PortBindings map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"PortBindings"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(data, &inspect); err != nil {
		return true, false
	}
	var current []int
	for spec := range inspect.HostConfig.PortBindings {
		if !strings.HasSuffix(spec, "/tcp") {
			continue
		}
		pStr := strings.TrimSuffix(spec, "/tcp")
		p, err := strconv.Atoi(pStr)
		if err != nil || p == 80 || p == 443 || p == 2019 {
			continue
		}
		current = append(current, p)
	}
	sort.Ints(current)
	want := c.filterExtraPorts(wantPorts)
	if len(current) != len(want) {
		return true, true
	}
	for i := range want {
		if current[i] != want[i] {
			return true, true
		}
	}
	return true, false
}

// EnsureCaddyWithPorts creates/starts ypanel-caddy with standard ports plus any custom site TCP ports.
func (c *Client) EnsureCaddyWithPorts(ctx context.Context, image string, envVars []string, extraPorts []int, recreate bool) error {
	if err := c.cfg.EnsureDirs(); err != nil {
		return err
	}
	if err := c.EnsureNetwork(ctx); err != nil {
		return err
	}
	cleanPorts := c.filterExtraPorts(extraPorts)

	// Inspect existing container to preserve its image and allow rollback on port conflict
	var prevPorts []int
	hadPrev := false
	code, inspectData, err := c.do(ctx, http.MethodGet, "/containers/ypanel-caddy/json", nil)
	if err == nil && code == http.StatusOK {
		hadPrev = true
		var ci struct {
			Config struct {
				Image string `json:"Image"`
			} `json:"Config"`
			HostConfig struct {
				PortBindings map[string][]struct {
					HostPort string `json:"HostPort"`
				} `json:"PortBindings"`
			} `json:"HostConfig"`
		}
		if json.Unmarshal(inspectData, &ci) == nil {
			if strings.TrimSpace(image) == "" && strings.TrimSpace(ci.Config.Image) != "" {
				image = strings.TrimSpace(ci.Config.Image)
			}
			for spec := range ci.HostConfig.PortBindings {
				if strings.HasSuffix(spec, "/tcp") {
					if p, pErr := strconv.Atoi(strings.TrimSuffix(spec, "/tcp")); pErr == nil && p != 80 && p != 443 && p != 2019 {
						prevPorts = append(prevPorts, p)
					}
				}
			}
		}
		if !recreate {
			if _, drift := c.CaddyNeedsPortSync(ctx, cleanPorts); drift {
				recreate = true
			}
		}
		if !recreate {
			return c.StartContainer(ctx, "ypanel-caddy")
		}
		_ = c.RemoveContainer(ctx, "ypanel-caddy", true)
	}
	if strings.TrimSpace(image) == "" {
		image = "caddy:2-alpine"
	}

	// Only pull if image is not already present locally (avoids slow Docker Hub round-trips on port sync)
	if imgCode, _, imgErr := c.do(ctx, http.MethodGet, "/images/"+url.PathEscape(image)+"/json", nil); imgErr != nil || imgCode != http.StatusOK {
		_ = c.PullImage(ctx, image)
	}

	// Ensure a valid initial Caddyfile exists
	if _, err := os.Stat(c.cfg.CaddyfilePath()); os.IsNotExist(err) {
		_ = os.WriteFile(c.cfg.CaddyfilePath(), []byte("{\n\tadmin 0.0.0.0:2019\n}\nimport /etc/caddy/sites/*.caddy\n"), 0o644)
	}

	exposed := map[string]any{
		"80/tcp":   struct{}{},
		"443/tcp":  struct{}{},
		"443/udp":  struct{}{},
		"2019/tcp": struct{}{},
	}
	bindings := map[string]any{
		"80/tcp":   []map[string]string{{"HostIp": "0.0.0.0", "HostPort": defaultPort(c.cfg.CaddyHTTPPort, "80")}},
		"443/tcp":  []map[string]string{{"HostIp": "0.0.0.0", "HostPort": defaultPort(c.cfg.CaddyHTTPSPort, "443")}},
		"443/udp":  []map[string]string{{"HostIp": "0.0.0.0", "HostPort": defaultPort(c.cfg.CaddyHTTPSPort, "443")}},
		"2019/tcp": []map[string]string{{"HostIp": "127.0.0.1", "HostPort": "2019"}},
	}
	for _, p := range cleanPorts {
		key := fmt.Sprintf("%d/tcp", p)
		exposed[key] = struct{}{}
		bindings[key] = []map[string]string{{"HostIp": "0.0.0.0", "HostPort": strconv.Itoa(p)}}
	}

	env := append([]string{"TZ=Asia/Shanghai"}, envVars...)
	payload := map[string]any{
		"Image":        image,
		"Env":          env,
		"ExposedPorts": exposed,
		"HostConfig": map[string]any{
			"RestartPolicy": map[string]any{"Name": "unless-stopped"},
			"Memory":        int64(256 * 1024 * 1024),
			"ExtraHosts":    []string{"host.docker.internal:host-gateway"},
			"LogConfig": map[string]any{
				"Type":   "json-file",
				"Config": map[string]string{"max-size": "20m", "max-file": "3"},
			},
			"PortBindings": bindings,
			"Binds": []string{
				c.cfg.CaddyfilePath() + ":/etc/caddy/Caddyfile:ro",
				c.cfg.CaddySitesDir() + ":/etc/caddy/sites:ro",
				c.cfg.CaddyCertsDir() + ":/etc/caddy/certs:ro",
				c.cfg.CaddyDataDir() + ":/data",
				c.cfg.CaddyLogsDir() + ":/var/log/caddy",
				c.cfg.SitesWWWDir() + ":/var/www:ro",
			},
		},
		"NetworkingConfig": map[string]any{
			"EndpointsConfig": map[string]any{
				NetworkName: map[string]any{},
			},
		},
	}

	code, data, err := c.do(ctx, http.MethodPost, "/containers/create?name=ypanel-caddy", payload)
	if err != nil {
		return err
	}
	if code != http.StatusCreated {
		return fmt.Errorf("create ypanel-caddy failed (%d): %s", code, string(data))
	}
	if err := c.StartContainer(ctx, "ypanel-caddy"); err != nil {
		if hadPrev && len(cleanPorts) > 0 {
			_ = c.RemoveContainer(ctx, "ypanel-caddy", true)
			_ = c.EnsureCaddyWithPorts(ctx, image, envVars, prevPorts, false)
		}
		return fmt.Errorf("启动 ypanel-caddy 失败（请检查自定义端口是否已被宿主机其他服务占用）: %w", err)
	}
	return nil
}

// EnsurePHPRuntime creates/starts a memory-bounded, CST-configured PHP-FPM runtime container (8.2 or 8.3).
func (c *Client) EnsurePHPRuntime(ctx context.Context, version string) error {
	if version != "8.2" && version != "8.3" {
		return fmt.Errorf("unsupported PHP version: %s (supported: 8.2, 8.3)", version)
	}
	if err := c.cfg.EnsureDirs(); err != nil {
		return err
	}
	if err := c.EnsureNetwork(ctx); err != nil {
		return err
	}

	slug := strings.ReplaceAll(version, ".", "")
	containerName := "ypanel-php" + slug
	image := fmt.Sprintf("php:%s-fpm-alpine", version)

	// If exists, start it
	code, _, err := c.do(ctx, http.MethodGet, "/containers/"+containerName+"/json", nil)
	if err == nil && code == http.StatusOK {
		return c.StartContainer(ctx, containerName)
	}

	// Write safe PHP-FPM pool config & timezone ini
	rtDir := filepath.Join(c.cfg.RuntimeDir(), "php"+slug)
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		return err
	}
	info := c.Info(ctx)
	maxC, startS, minS, maxS := CalcSafePHPChildren(info.MemTotalMB)
	wwwConf := fmt.Sprintf(`[www]
user = www-data
group = www-data
listen = 9000
pm = dynamic
pm.max_children = %d
pm.start_servers = %d
pm.min_spare_servers = %d
pm.max_spare_servers = %d
pm.max_requests = 500
request_terminate_timeout = 30s
request_slowlog_timeout = 3s
slowlog = /proc/self/fd/2
`, maxC, startS, minS, maxS)
	customIni := "date.timezone = Asia/Shanghai\nupload_max_filesize = 64M\npost_max_size = 64M\nmemory_limit = 256M\n"

	wwwPath := filepath.Join(rtDir, "www.conf")
	iniPath := filepath.Join(rtDir, "custom.ini")
	if err := os.WriteFile(wwwPath, []byte(wwwConf), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(iniPath, []byte(customIni), 0o644); err != nil {
		return err
	}

	_ = c.PullImage(ctx, image)

	memLimit := int64(512 * 1024 * 1024)
	if info.MemTotalMB >= 4096 {
		memLimit = int64(1024 * 1024 * 1024)
	}

	payload := map[string]any{
		"Image": image,
		"Env":   []string{"TZ=Asia/Shanghai"},
		"HostConfig": map[string]any{
			"RestartPolicy": map[string]any{"Name": "unless-stopped"},
			"Memory":        memLimit,
			"LogConfig": map[string]any{
				"Type":   "json-file",
				"Config": map[string]string{"max-size": "20m", "max-file": "3"},
			},
			"Binds": []string{
				c.cfg.SitesWWWDir() + ":/var/www",
				wwwPath + ":/usr/local/etc/php-fpm.d/www.conf:ro",
				iniPath + ":/usr/local/etc/php/conf.d/zz-custom.ini:ro",
			},
		},
		"NetworkingConfig": map[string]any{
			"EndpointsConfig": map[string]any{
				NetworkName: map[string]any{},
			},
		},
	}

	code, data, err := c.do(ctx, http.MethodPost, "/containers/create?name="+containerName, payload)
	if err != nil {
		return err
	}
	if code != http.StatusCreated {
		return fmt.Errorf("create %s failed (%d): %s", containerName, code, string(data))
	}
	return c.StartContainer(ctx, containerName)
}

func defaultPort(v, fallback string) string {
	if t := strings.TrimSpace(v); t != "" {
		return t
	}
	return fallback
}

type ImageSummary struct {
	ID         string   `json:"id"`
	ShortID    string   `json:"short_id"`
	RepoTags   []string `json:"repo_tags"`
	SizeBytes  int64    `json:"size_bytes"`
	SizeMB     float64  `json:"size_mb"`
	Created    int64    `json:"created"`
	Dangling   bool     `json:"dangling"`
	InUse      bool     `json:"in_use"`
	Containers []string `json:"containers,omitempty"`
}

func (c *Client) ListImages(ctx context.Context) ([]ImageSummary, error) {
	code, data, err := c.do(ctx, http.MethodGet, "/images/json", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("docker list images failed: HTTP %d", code)
	}

	var raw []struct {
		ID       string   `json:"Id"`
		RepoTags []string `json:"RepoTags"`
		Size     int64    `json:"Size"`
		Created  int64    `json:"Created"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	// Cross-reference containers to mark which images are currently in use
	usedByImg := make(map[string][]string)
	if ctsCode, ctsData, ctsErr := c.do(ctx, http.MethodGet, "/containers/json?all=1", nil); ctsErr == nil && ctsCode == http.StatusOK {
		var cts []struct {
			ImageID string   `json:"ImageID"`
			Image   string   `json:"Image"`
			Names   []string `json:"Names"`
		}
		if json.Unmarshal(ctsData, &cts) == nil {
			for _, ct := range cts {
				cname := ""
				if len(ct.Names) > 0 {
					cname = strings.TrimPrefix(ct.Names[0], "/")
				}
				if cname == "" {
					continue
				}
				if ct.ImageID != "" {
					usedByImg[ct.ImageID] = append(usedByImg[ct.ImageID], cname)
				}
				if ct.Image != "" {
					usedByImg[ct.Image] = append(usedByImg[ct.Image], cname)
				}
			}
		}
	}

	out := make([]ImageSummary, 0, len(raw))
	for _, r := range raw {
		short := strings.TrimPrefix(r.ID, "sha256:")
		if len(short) > 12 {
			short = short[:12]
		}
		tags := r.RepoTags
		dangling := false
		if len(tags) == 0 || (len(tags) == 1 && tags[0] == "<none>:<none>") {
			tags = []string{"<none>:<none>"}
			dangling = true
		}

		seenC := make(map[string]bool)
		var cList []string
		for _, cn := range usedByImg[r.ID] {
			if !seenC[cn] {
				seenC[cn] = true
				cList = append(cList, cn)
			}
		}
		for _, tag := range tags {
			for _, cn := range usedByImg[tag] {
				if !seenC[cn] {
					seenC[cn] = true
					cList = append(cList, cn)
				}
			}
		}
		sort.Strings(cList)

		sizeMB := float64(r.Size) / (1024 * 1024)
		sizeMB = float64(int64(sizeMB*10+0.5)) / 10

		out = append(out, ImageSummary{
			ID:         r.ID,
			ShortID:    short,
			RepoTags:   tags,
			SizeBytes:  r.Size,
			SizeMB:     sizeMB,
			Created:    r.Created,
			Dangling:   dangling,
			InUse:      len(cList) > 0,
			Containers: cList,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].ShortID < out[j].ShortID
	})
	return out, nil
}

func (c *Client) RemoveImage(ctx context.Context, idOrRef string, force bool) error {
	q := ""
	if force {
		q = "?force=1"
	}
	code, data, err := c.do(ctx, http.MethodDelete, "/images/"+url.PathEscape(idOrRef)+q, nil)
	if err != nil {
		return err
	}
	if code >= 400 {
		return fmt.Errorf("remove image failed (%d): %s", code, strings.TrimSpace(string(data)))
	}
	return nil
}

func (c *Client) PruneImages(ctx context.Context, all bool) (deletedCount int, reclaimedBytes int64, err error) {
	path := "/images/prune"
	if all {
		path += "?filters=" + url.QueryEscape(`{"dangling":["false"]}`)
	}
	code, data, err := c.do(ctx, http.MethodPost, path, nil)
	if err != nil {
		return 0, 0, err
	}
	if code != http.StatusOK {
		return 0, 0, fmt.Errorf("prune images failed (%d): %s", code, strings.TrimSpace(string(data)))
	}
	var res struct {
		ImagesDeleted  []any `json:"ImagesDeleted"`
		SpaceReclaimed int64 `json:"SpaceReclaimed"`
	}
	_ = json.Unmarshal(data, &res)
	return len(res.ImagesDeleted), res.SpaceReclaimed, nil
}

func (c *Client) StreamPullImage(ctx context.Context, image string, out chan<- string) error {
	defer close(out)
	img := strings.TrimSpace(image)
	if img == "" {
		return fmt.Errorf("镜像名称不能为空")
	}
	out <- "📥 正在执行: docker pull " + img
	cmd := exec.CommandContext(ctx, "docker", "pull", img)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		out <- "❌ 启动失败: " + err.Error()
		_ = pw.Close()
		_ = pr.Close()
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case out <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	waitErr := cmd.Wait()
	_ = pw.Close()
	<-done
	_ = pr.Close()
	if waitErr != nil {
		out <- "❌ 拉取失败: " + waitErr.Error()
		return waitErr
	}
	out <- "✅ 镜像拉取完成！"
	return nil
}
