package stacks

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"ypanel/internal/config"
	"ypanel/internal/docker"
	"ypanel/internal/store"
)

type StackServiceStatus struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	Running   bool   `json:"running"`
	Status    string `json:"status"`
}

type StackBindTarget struct {
	StackName   string `json:"stack_name"`
	SiteType    string `json:"site_type"` // "php" | "proxy"
	Runtime     string `json:"runtime"`   // "php" | "nodejs" | "python"
	Label       string `json:"label"`
	Container   string `json:"container"`
	Upstream    string `json:"upstream"`
	PHPVersion  string `json:"php_version,omitempty"`
	DefaultRoot string `json:"default_root,omitempty"`
	Running     bool   `json:"running"`
}

type StackInfo struct {
	Name        string               `json:"name"`
	Dir         string               `json:"dir"`
	Services    []StackServiceStatus `json:"services"`
	BindTargets []StackBindTarget    `json:"bind_targets,omitempty"`
	RunningCnt  int                  `json:"running_count"`
	TotalCnt    int                  `json:"total_count"`
	UpdatedAt   int64                `json:"updated_at"`
}

type DBEnvPreset struct {
	ID      string         `json:"id"`
	Label   string         `json:"label"`
	Stack   string         `json:"stack"`
	Type    string         `json:"type"` // mysql | mongodb | redis | postgres
	EnvVars []store.EnvVar `json:"env_vars"`
}

type Manager struct {
	cfg           *config.Config
	docker        *docker.Client
	verMu         sync.Mutex
	verCache      *VersionCatalog
	verRefreshing bool
}

func NewManager(cfg *config.Config, dc *docker.Client) *Manager {
	return &Manager{cfg: cfg, docker: dc}
}

func (m *Manager) StackDir(name string) (string, error) {
	clean, err := SanitizeStackName(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.cfg.StacksDir(), clean), nil
}

func (m *Manager) SaveStack(gen *GeneratedStack) error {
	if err := m.cfg.EnsureDirs(); err != nil {
		return err
	}
	dir, err := m.StackDir(gen.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(gen.ComposeYAML), 0o644); err != nil {
		return err
	}
	if strings.TrimSpace(gen.EnvContent) != "" {
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(gen.EnvContent), 0o600); err != nil {
			return err
		}
	}
	for rel, content := range gen.ExtraFiles {
		// Starter app files go into /opt/ypanel/apps/<stack>/ without overwriting existing user code
		if strings.HasPrefix(rel, "app/") {
			appFile := filepath.Join(m.cfg.AppsDir(), gen.Name, strings.TrimPrefix(rel, "app/"))
			if _, statErr := os.Stat(appFile); os.IsNotExist(statErr) {
				_ = os.MkdirAll(filepath.Dir(appFile), 0o755)
				_ = os.WriteFile(appFile, []byte(content), 0o644)
			}
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) ReadStackFiles(name string) (composeYAML, envContent string, err error) {
	dir, err := m.StackDir(name)
	if err != nil {
		return "", "", err
	}
	cBytes, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if err != nil {
		return "", "", err
	}
	eBytes, _ := os.ReadFile(filepath.Join(dir, ".env"))
	return string(cBytes), string(eBytes), nil
}

func (m *Manager) UpdateStackFiles(name, composeYAML, envContent string) error {
	dir, err := m.StackDir(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("环境栈 %s 不存在", name)
	}
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(composeYAML), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600)
}

var containerNameRe = regexp.MustCompile(`(?m)^\s*container_name:\s*["']?([^"'\s#]+)["']?`)

func (m *Manager) ListStacks(ctx context.Context) ([]StackInfo, error) {
	_ = m.cfg.EnsureDirs()
	entries, err := os.ReadDir(m.cfg.StacksDir())
	if err != nil {
		return []StackInfo{}, nil
	}

	// Map running/stopped Docker containers by name
	byName := make(map[string]docker.ContainerSummary)
	if cts, err := m.docker.ListContainers(ctx); err == nil {
		for _, ct := range cts {
			byName[ct.Name] = ct
		}
	}

	out := make([]StackInfo, 0)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(m.cfg.StacksDir(), e.Name())
		cf := filepath.Join(dir, "docker-compose.yml")
		raw, err := os.ReadFile(cf)
		if err != nil {
			continue
		}
		stat, _ := os.Stat(cf)
		var updated int64
		if stat != nil {
			updated = stat.ModTime().Unix()
		}

		matches := containerNameRe.FindAllStringSubmatch(string(raw), -1)
		svcs := make([]StackServiceStatus, 0, len(matches))
		running := 0
		if len(matches) > 0 {
			for _, mm := range matches {
				cname := mm[1]
				st := StackServiceStatus{Name: cname, Container: cname, Status: "未创建"}
				if ct, ok := byName[cname]; ok {
					st.Running = ct.State == "running"
					st.Status = ct.Status
					if st.Running {
						running++
					}
				}
				svcs = append(svcs, st)
			}
		} else {
			// Fallback for imported custom docker-compose.yml files without explicit container_name
			for _, svcKey := range parseComposeServiceKeys(string(raw)) {
				cand1 := e.Name() + "-" + svcKey + "-1"
				cand2 := e.Name() + "_" + svcKey + "_1"
				st := StackServiceStatus{Name: svcKey, Container: cand1, Status: "未创建"}
				if ct, ok := byName[cand1]; ok {
					st.Container = cand1
					st.Running = ct.State == "running"
					st.Status = ct.Status
					if st.Running {
						running++
					}
				} else if ct, ok := byName[cand2]; ok {
					st.Container = cand2
					st.Running = ct.State == "running"
					st.Status = ct.Status
					if st.Running {
						running++
					}
				}
				svcs = append(svcs, st)
			}
		}

		targets := extractBindTargets(e.Name(), dir, string(raw), byName)
		out = append(out, StackInfo{
			Name:        e.Name(),
			Dir:         dir,
			Services:    svcs,
			BindTargets: targets,
			RunningCnt:  running,
			TotalCnt:    len(svcs),
			UpdatedAt:   updated,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out, nil
}

// RunComposeStream executes a docker compose action (up|pull|restart|down) and streams stdout+stderr lines.
func (m *Manager) RunComposeStream(ctx context.Context, name, op string, out chan<- string) error {
	defer close(out)
	dir, err := m.StackDir(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "docker-compose.yml")); err != nil {
		return fmt.Errorf("未找到 %s/docker-compose.yml", name)
	}
	if !m.docker.Info(ctx).Available {
		out <- "⚠️ 当前环境未检测到 Docker 守护进程（Windows 本地开发模式仅生成并保存了标准 docker-compose.yml，部署到 Linux VPS 后点击启动即可自动拉取运行）"
		return nil
	}

	if op == "up" {
		out <- "🌐 检查共享隔离网络 ypanel-net ..."
		if err := m.docker.EnsureNetwork(ctx); err != nil {
			out <- "❌ 创建网络失败: " + err.Error()
			return err
		}
	}

	var args []string
	switch op {
	case "up":
		args = []string{"compose", "up", "-d", "--build", "--remove-orphans"}
	case "pull":
		args = []string{"compose", "pull"}
	case "restart":
		args = []string{"compose", "restart"}
	case "down":
		args = []string{"compose", "down"}
	default:
		return fmt.Errorf("不支持的操作: %s", op)
	}

	out <- fmt.Sprintf("🐳 执行: docker %s (目录: %s)", strings.Join(args, " "), dir)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		out <- "❌ 启动命令失败: " + err.Error()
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
		out <- "❌ 执行失败: " + waitErr.Error()
		return waitErr
	}
	out <- "✅ 操作完成！"
	return nil
}

// StreamLogs streams live `docker compose logs -f --tail 100` for a stack.
func (m *Manager) StreamLogs(ctx context.Context, name string, out chan<- string) {
	defer close(out)
	dir, err := m.StackDir(name)
	if err != nil {
		return
	}
	if !m.docker.Info(ctx).Available {
		out <- "当前本机未连接 Docker，无法查看容器日志"
		return
	}
	cmd := exec.CommandContext(ctx, "docker", "compose", "logs", "-f", "--tail", "120")
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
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

func (m *Manager) DeleteStack(ctx context.Context, name string, removeVolumes bool) error {
	dir, err := m.StackDir(name)
	if err != nil {
		return err
	}
	if m.docker.Info(ctx).Available {
		args := []string{"compose", "down"}
		if removeVolumes {
			args = append(args, "-v")
		}
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Dir = dir
		_ = cmd.Run()
	}
	return os.RemoveAll(dir)
}

// CollectDBEnvPresets scans saved stacks to provide 1-click DB connection presets for Git Deploy projects.
func (m *Manager) CollectDBEnvPresets() []DBEnvPreset {
	entries, err := os.ReadDir(m.cfg.StacksDir())
	if err != nil {
		return []DBEnvPreset{}
	}
	var out []DBEnvPreset
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sname := e.Name()
		dir := filepath.Join(m.cfg.StacksDir(), sname)
		envMap := parseEnvFile(filepath.Join(dir, ".env"))
		composeBytes, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
		cText := string(composeBytes)

		if strings.Contains(cText, "ypanel-mysql-"+sname) && envMap["MYSQL_DATABASE"] != "" {
			out = append(out, DBEnvPreset{
				ID:    sname + ":mysql",
				Label: fmt.Sprintf("MySQL (%s · ypanel-mysql-%s)", sname, sname),
				Stack: sname,
				Type:  "mysql",
				EnvVars: []store.EnvVar{
					{Key: "MYSQL_HOST", Value: "ypanel-mysql-" + sname},
					{Key: "MYSQL_PORT", Value: "3306"},
					{Key: "MYSQL_DATABASE", Value: envMap["MYSQL_DATABASE"]},
					{Key: "MYSQL_USER", Value: envMap["MYSQL_USER"]},
					{Key: "MYSQL_PASSWORD", Value: envMap["MYSQL_PASSWORD"]},
				},
			})
		}
		if strings.Contains(cText, "ypanel-mongo-"+sname) && envMap["MONGO_INITDB_ROOT_USERNAME"] != "" {
			uri := fmt.Sprintf("mongodb://%s:%s@ypanel-mongo-%s:27017/%s?authSource=admin",
				envMap["MONGO_INITDB_ROOT_USERNAME"], envMap["MONGO_INITDB_ROOT_PASSWORD"], sname, envMap["MONGO_INITDB_DATABASE"])
			out = append(out, DBEnvPreset{
				ID:    sname + ":mongodb",
				Label: fmt.Sprintf("MongoDB (%s · ypanel-mongo-%s)", sname, sname),
				Stack: sname,
				Type:  "mongodb",
				EnvVars: []store.EnvVar{
					{Key: "MONGODB_URI", Value: uri},
				},
			})
		}
		if strings.Contains(cText, "ypanel-pg-"+sname) && envMap["POSTGRES_DB"] != "" {
			dsn := fmt.Sprintf("postgres://%s:%s@ypanel-pg-%s:5432/%s?sslmode=disable",
				envMap["POSTGRES_USER"], envMap["POSTGRES_PASSWORD"], sname, envMap["POSTGRES_DB"])
			out = append(out, DBEnvPreset{
				ID:    sname + ":postgres",
				Label: fmt.Sprintf("PostgreSQL (%s · ypanel-pg-%s)", sname, sname),
				Stack: sname,
				Type:  "postgres",
				EnvVars: []store.EnvVar{
					{Key: "DATABASE_URL", Value: dsn},
				},
			})
		}
		if strings.Contains(cText, "ypanel-redis-"+sname) && envMap["REDIS_PASSWORD"] != "" {
			out = append(out, DBEnvPreset{
				ID:    sname + ":redis",
				Label: fmt.Sprintf("Redis (%s · ypanel-redis-%s)", sname, sname),
				Stack: sname,
				Type:  "redis",
				EnvVars: []store.EnvVar{
					{Key: "REDIS_HOST", Value: "ypanel-redis-" + sname},
					{Key: "REDIS_PORT", Value: "6379"},
					{Key: "REDIS_PASSWORD", Value: envMap["REDIS_PASSWORD"]},
				},
			})
		}
	}
	return out
}

func parseEnvFile(p string) map[string]string {
	out := make(map[string]string)
	data, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '='); idx > 0 {
			out[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
		}
	}
	return out
}

var (
	phpFromRe     = regexp.MustCompile(`(?m)^FROM\s+php:([0-9]+\.[0-9]+)`)
	portEnvRe     = regexp.MustCompile(`(?i)^\s*PORT:\s*["']?(\d+)["']?`)
	serviceKeyRe  = regexp.MustCompile(`^  ([a-zA-Z0-9_-]+):\s*$`)
	ctrLineRe     = regexp.MustCompile(`^\s+container_name:\s*["']?([^"'\s#]+)["']?`)
	imageLineRe   = regexp.MustCompile(`^\s+image:\s*["']?([^"'\s#]+)["']?`)
	portMappingRe = regexp.MustCompile(`(?:\d+\.\d+\.\d+\.\d+:)?(?:\$\{[^}]+\}|\d+):(\d+)`)
	exposePortRe  = regexp.MustCompile(`^\s*-\s*["']?(\d+)(?:/tcp)?["']?`)
)

func isInfraService(svcKey, cname, image string) bool {
	joined := strings.ToLower(svcKey + " " + cname + " " + image)
	for _, kw := range []string{"mysql", "mariadb", "redis", "mongo", "postgres", "memcached", "clickhouse", "elasticsearch"} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func extractBindTargets(stackName, stackDir, composeText string, byName map[string]docker.ContainerSummary) []StackBindTarget {
	type parsedSvc struct {
		key       string
		container string
		image     string
		port      string
	}

	var services []parsedSvc
	var cur *parsedSvc
	inServices := false
	inExposeOrPorts := false

	for _, rawLine := range strings.Split(composeText, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			inServices = strings.TrimSpace(line) == "services:"
			inExposeOrPorts = false
			cur = nil
			continue
		}
		if !inServices {
			continue
		}
		if m := serviceKeyRe.FindStringSubmatch(line); len(m) == 2 {
			services = append(services, parsedSvc{key: m[1]})
			cur = &services[len(services)-1]
			inExposeOrPorts = false
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := ctrLineRe.FindStringSubmatch(line); len(m) == 2 {
			cur.container = m[1]
			inExposeOrPorts = false
			continue
		}
		if m := imageLineRe.FindStringSubmatch(line); len(m) == 2 {
			cur.image = m[1]
			inExposeOrPorts = false
			continue
		}
		if m := portEnvRe.FindStringSubmatch(line); len(m) == 2 {
			cur.port = m[1]
			continue
		}
		if trimmed == "ports:" || trimmed == "expose:" {
			inExposeOrPorts = true
			continue
		}
		if inExposeOrPorts {
			if !strings.HasPrefix(trimmed, "-") {
				inExposeOrPorts = false
				continue
			}
			if cur.port == "" {
				if pm := portMappingRe.FindStringSubmatch(trimmed); len(pm) == 2 {
					cur.port = pm[1]
				} else if em := exposePortRe.FindStringSubmatch(line); len(em) == 2 {
					cur.port = em[1]
				}
			}
		}
	}

	var out []StackBindTarget
	seen := make(map[string]bool)
	for _, svc := range services {
		cname := svc.container
		if cname == "" || seen[cname] {
			continue
		}
		seen[cname] = true
		ct, exists := byName[cname]
		running := exists && ct.State == "running"

		switch {
		case strings.HasPrefix(cname, "ypanel-php") || strings.Contains(strings.ToLower(svc.image), "php"):
			ver := "8.2"
			if dfBytes, err := os.ReadFile(filepath.Join(stackDir, "php", "Dockerfile")); err == nil {
				if vm := phpFromRe.FindStringSubmatch(string(dfBytes)); len(vm) == 2 {
					ver = vm[1]
				}
			} else if strings.Contains(cname, "83") || strings.Contains(svc.key, "83") {
				ver = "8.3"
			}
			out = append(out, StackBindTarget{
				StackName:   stackName,
				SiteType:    "php",
				Runtime:     "php",
				Label:       fmt.Sprintf("%s · PHP %s", stackName, ver),
				Container:   cname,
				Upstream:    cname + ":9000",
				PHPVersion:  ver,
				DefaultRoot: stackName,
				Running:     running,
			})
		case strings.HasPrefix(cname, "ypanel-node-"):
			port := defaultStr(svc.port, "3000")
			out = append(out, StackBindTarget{
				StackName: stackName,
				SiteType:  "proxy",
				Runtime:   "nodejs",
				Label:     fmt.Sprintf("%s · Node.js (:%s)", stackName, port),
				Container: cname,
				Upstream:  cname + ":" + port,
				Running:   running,
			})
		case strings.HasPrefix(cname, "ypanel-py-"):
			port := defaultStr(svc.port, "8000")
			out = append(out, StackBindTarget{
				StackName: stackName,
				SiteType:  "proxy",
				Runtime:   "python",
				Label:     fmt.Sprintf("%s · Python (:%s)", stackName, port),
				Container: cname,
				Upstream:  cname + ":" + port,
				Running:   running,
			})
		default:
			if isInfraService(svc.key, cname, svc.image) {
				continue
			}
			port := defaultStr(svc.port, "8080")
			out = append(out, StackBindTarget{
				StackName: stackName,
				SiteType:  "proxy",
				Runtime:   "custom",
				Label:     fmt.Sprintf("%s · %s (:%s)", stackName, svc.key, port),
				Container: cname,
				Upstream:  cname + ":" + port,
				Running:   running,
			})
		}
	}
	return out
}

// ListBindTargets collects all web-bindable services (PHP, Node.js, Python, or custom HTTP apps) across saved stacks.
func (m *Manager) ListBindTargets(ctx context.Context) []StackBindTarget {
	stacksList, err := m.ListStacks(ctx)
	if err != nil {
		return []StackBindTarget{}
	}
	out := make([]StackBindTarget, 0)
	for _, st := range stacksList {
		out = append(out, st.BindTargets...)
	}
	return out
}

type StackFileItem struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ReadAllStackFiles lists editable text files inside a stack directory (compose, .env, Dockerfiles, conf/ini).
func (m *Manager) ReadAllStackFiles(name string) ([]StackFileItem, error) {
	dir, err := m.StackDir(name)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("环境栈 %s 不存在", name)
	}
	var out []StackFileItem
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.Count(rel, "/") > 2 {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512*1024 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		out = append(out, StackFileItem{Path: rel, Content: string(data)})
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		prio := func(p string) int {
			switch p {
			case "docker-compose.yml":
				return 0
			case ".env":
				return 1
			default:
				return 2
			}
		}
		pi, pj := prio(out[i].Path), prio(out[j].Path)
		if pi != pj {
			return pi < pj
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// WriteStackFile safely updates a single file inside a stack directory (preventing path traversal).
func (m *Manager) WriteStackFile(name, relPath, content string) error {
	dir, err := m.StackDir(name)
	if err != nil {
		return err
	}
	cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if cleanRel == "." || cleanRel == "" || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
		return fmt.Errorf("非法文件路径: %s", relPath)
	}
	target := filepath.Join(dir, cleanRel)
	absDir, _ := filepath.Abs(dir)
	absTarget, _ := filepath.Abs(target)
	if absTarget != absDir && !strings.HasPrefix(absTarget, absDir+string(os.PathSeparator)) {
		return fmt.Errorf("禁止访问栈目录外的文件")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if filepath.Base(target) == ".env" {
		mode = 0o600
	}
	return os.WriteFile(target, []byte(content), mode)
}

// parseComposeServiceKeys extracts top-level service keys under `services:` for custom compose files.
func parseComposeServiceKeys(yamlText string) []string {
	var keys []string
	inServices := false
	svcIndent := -1
	for _, rawLine := range strings.Split(yamlText, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			inServices = trimmed == "services:" || strings.HasPrefix(trimmed, "services:")
			svcIndent = -1
			continue
		}
		if !inServices {
			continue
		}
		if svcIndent == -1 {
			svcIndent = indent
		}
		if indent == svcIndent && strings.HasSuffix(trimmed, ":") {
			k := strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			if k != "" && !strings.ContainsAny(k, " \t") {
				keys = append(keys, k)
			}
		}
	}
	return keys
}

// ValidateComposeYAML checks basic syntax and (when Docker Compose is available) validates via `docker compose config -q`.
func (m *Manager) ValidateComposeYAML(ctx context.Context, composeYAML, envContent string) error {
	if !strings.Contains(composeYAML, "services:") {
		return fmt.Errorf("docker-compose.yml 缺少 services: 根节点")
	}
	if len(parseComposeServiceKeys(composeYAML)) == 0 {
		return fmt.Errorf("未在 services: 下识别到任何有效服务定义")
	}
	if m.docker == nil || !m.docker.Info(ctx).Available {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "ypanel-compose-val-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmpDir)
	_ = os.WriteFile(filepath.Join(tmpDir, "docker-compose.yml"), []byte(composeYAML), 0o644)
	if strings.TrimSpace(envContent) != "" {
		_ = os.WriteFile(filepath.Join(tmpDir, ".env"), []byte(envContent), 0o600)
	}
	cmd := exec.CommandContext(ctx, "docker", "compose", "config", "-q")
	cmd.Dir = tmpDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("Compose 语法校验失败: %s", msg)
	}
	return nil
}
