package deploy

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/docker"
	"ypanel/internal/store"
)

const maxKeptReleases = 5

// Engine orchestrates queued Git builds, live SSE log streaming, blue/green Docker cutovers, and instant rollbacks.
type Engine struct {
	cfg    *config.Config
	store  *store.Store
	caddy  *caddy.Manager
	docker *docker.Client

	queue  chan int64
	stopCh chan struct{}

	subMu     sync.Mutex
	subs      map[int64]map[chan string]struct{}
	onFailure func(projectName, errMsg string)
}

func (e *Engine) SetOnFailure(fn func(projectName, errMsg string)) {
	e.onFailure = fn
}

func NewEngine(cfg *config.Config, st *store.Store, cm *caddy.Manager, dc *docker.Client) *Engine {
	e := &Engine{
		cfg:    cfg,
		store:  st,
		caddy:  cm,
		docker: dc,
		queue:  make(chan int64, 32),
		stopCh: make(chan struct{}),
		subs:   make(map[int64]map[chan string]struct{}),
	}
	go e.worker()
	return e
}

func (e *Engine) Stop() {
	select {
	case <-e.stopCh:
	default:
		close(e.stopCh)
	}
}

func GenerateSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// VerifyGitHubSignature validates X-Hub-Signature-256 ("sha256=<hex>") in constant time.
func VerifyGitHubSignature(secret string, payload []byte, sigHeader string) bool {
	if secret == "" || !strings.HasPrefix(sigHeader, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(strings.TrimSpace(sigHeader))) == 1
}

// Trigger queues a new deployment for a project.
func (e *Engine) Trigger(projectID int64, trigger string) (*store.Deployment, error) {
	proj, err := e.store.GetGitProject(projectID)
	if err != nil {
		return nil, err
	}
	if err := e.cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	dep := &store.Deployment{
		ProjectID: proj.ID,
		Status:    "queued",
		Trigger:   trigger,
		Branch:    proj.Branch,
	}
	created, err := e.store.CreateDeployment(dep)
	if err != nil {
		return nil, err
	}
	created.LogPath = filepath.Join(e.cfg.DeployLogsDir(), fmt.Sprintf("deploy-%d.log", created.ID))
	_ = e.store.UpdateDeployment(created)

	e.appendLog(created, fmt.Sprintf("⏳ 已进入串行构建队列 (项目: %s, 分支: %s, 触发方式: %s)", proj.Name, proj.Branch, trigger))

	select {
	case e.queue <- created.ID:
	default:
		created.Status = "failed"
		created.ErrorMsg = "构建队列已满，请稍后再试"
		created.FinishedAt = time.Now().Unix()
		_ = e.store.UpdateDeployment(created)
		return created, errors.New(created.ErrorMsg)
	}
	return created, nil
}

// Rollback switches a project back to a historical ready deployment without rebuilding.
func (e *Engine) Rollback(targetDeployID int64) (*store.Deployment, error) {
	target, err := e.store.GetDeployment(targetDeployID)
	if err != nil {
		return nil, err
	}
	if target.Status != "ready" || target.ReleasePath == "" {
		return nil, errors.New("只能回滚到已成功发布的版本")
	}
	proj, err := e.store.GetGitProject(target.ProjectID)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	rec, err := e.store.CreateDeployment(&store.Deployment{
		ProjectID:    proj.ID,
		Status:       "building",
		Trigger:      "rollback",
		CommitSHA:    target.CommitSHA,
		CommitMsg:    fmt.Sprintf("回滚至 #%d (%s)", target.ID, target.CommitMsg),
		Branch:       target.Branch,
		DetectedType: target.DetectedType,
		ReleasePath:  target.ReleasePath,
	})
	if err != nil {
		return nil, err
	}
	rec.LogPath = filepath.Join(e.cfg.DeployLogsDir(), fmt.Sprintf("deploy-%d.log", rec.ID))
	_ = e.store.UpdateDeployment(rec)

	e.appendLog(rec, fmt.Sprintf("⏪ 开始回滚项目 %s 至部署 #%d (commit: %s)...", proj.Name, target.ID, target.CommitSHA))

	var rbErr error
	if target.DetectedType == "docker" || target.DetectedType == "node_server" {
		rbErr = e.activateDockerImage(context.Background(), proj, rec, target.ReleasePath)
	} else {
		if _, statErr := os.Stat(target.ReleasePath); statErr != nil {
			rbErr = fmt.Errorf("历史发布目录已清理或不存在: %s", target.ReleasePath)
		} else {
			baseDir := filepath.Join(e.cfg.SitesWWWDir(), fmt.Sprintf("git-%d", proj.ID))
			if err := switchCurrentLink(baseDir, target.ReleasePath); err != nil {
				rbErr = err
			} else {
				rbErr = e.syncLinkedSite(proj, target.DetectedType, baseDir, target.ReleasePath, "")
			}
		}
	}

	rec.DurationMs = time.Since(start).Milliseconds()
	rec.FinishedAt = time.Now().Unix()
	if rbErr != nil {
		rec.Status = "failed"
		rec.ErrorMsg = rbErr.Error()
		e.appendLog(rec, "❌ 回滚失败: "+rbErr.Error())
		_ = e.store.UpdateDeployment(rec)
		e.closeSubscribers(rec.ID)
		return rec, rbErr
	}

	rec.Status = "ready"
	proj.ActiveDeployID = rec.ID
	_ = e.store.UpdateGitProject(proj)
	_ = e.store.UpdateDeployment(rec)
	e.appendLog(rec, fmt.Sprintf("✅ 回滚成功！耗时 %dms", rec.DurationMs))
	e.closeSubscribers(rec.ID)
	return rec, nil
}

func (e *Engine) worker() {
	for {
		select {
		case <-e.stopCh:
			return
		case deployID := <-e.queue:
			e.runDeployment(deployID)
		}
	}
}

func (e *Engine) runDeployment(deployID int64) {
	dep, err := e.store.GetDeployment(deployID)
	if err != nil {
		return
	}
	proj, err := e.store.GetGitProject(dep.ProjectID)
	if err != nil {
		dep.Status = "failed"
		dep.ErrorMsg = "关联项目不存在"
		dep.FinishedAt = time.Now().Unix()
		_ = e.store.UpdateDeployment(dep)
		e.closeSubscribers(dep.ID)
		return
	}

	start := time.Now()
	dep.Status = "building"
	_ = e.store.UpdateDeployment(dep)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	runErr := e.executePipeline(ctx, proj, dep)
	dep.DurationMs = time.Since(start).Milliseconds()
	dep.FinishedAt = time.Now().Unix()

	if runErr != nil {
		dep.Status = "failed"
		dep.ErrorMsg = runErr.Error()
		e.appendLog(dep, fmt.Sprintf("❌ 部署失败 (%dms): %s", dep.DurationMs, runErr.Error()))
		if e.onFailure != nil {
			e.onFailure(proj.Name, runErr.Error())
		}
	} else {
		dep.Status = "ready"
		proj.ActiveDeployID = dep.ID
		_ = e.store.UpdateGitProject(proj)
		e.appendLog(dep, fmt.Sprintf("🎉 部署完成并已生效！总耗时 %.1fs", float64(dep.DurationMs)/1000.0))
	}
	_ = e.store.UpdateDeployment(dep)
	e.closeSubscribers(dep.ID)
}

func (e *Engine) executePipeline(ctx context.Context, proj *store.GitProject, dep *store.Deployment) error {
	// 1. Resolve GitHub token (project-specific overrides global setting)
	token := strings.TrimSpace(proj.GitToken)
	if token == "" {
		if globalTok, err := e.store.GetSetting("github_token"); err == nil {
			token = strings.TrimSpace(globalTok)
		}
	}

	// 2. Shallow clone repository into fresh build workspace
	buildRoot := filepath.Join(e.cfg.BuildsDir(), fmt.Sprintf("proj-%d", proj.ID))
	srcDir := filepath.Join(buildRoot, "src")
	_ = os.RemoveAll(srcDir)
	if err := os.MkdirAll(buildRoot, 0o755); err != nil {
		return err
	}

	e.appendLog(dep, fmt.Sprintf("📥 正在拉取仓库 %s (分支: %s)...", proj.RepoURL, proj.Branch))
	cloneArgs := []string{}
	if token != "" && strings.HasPrefix(strings.ToLower(proj.RepoURL), "https://") {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		cloneArgs = append(cloneArgs, "-c", "http.extraHeader=AUTHORIZATION: basic "+basic)
	}
	cloneArgs = append(cloneArgs, "clone", "--depth", "1", "--branch", proj.Branch, proj.RepoURL, srcDir)
	if err := e.runCmdStream(ctx, dep, buildRoot, nil, "git", cloneArgs...); err != nil {
		return fmt.Errorf("git clone 失败: %w", err)
	}

	// Read commit metadata
	if sha, err := captureCmd(srcDir, "git", "rev-parse", "--short", "HEAD"); err == nil {
		dep.CommitSHA = strings.TrimSpace(sha)
	}
	if msg, err := captureCmd(srcDir, "git", "log", "-1", "--pretty=%s"); err == nil {
		dep.CommitMsg = strings.TrimSpace(msg)
	}
	_ = e.store.UpdateDeployment(dep)
	e.appendLog(dep, fmt.Sprintf("📌 Commit: %s — %s", dep.CommitSHA, dep.CommitMsg))

	// 3. Resolve working directory (Monorepo RootDir support)
	workDir := srcDir
	if sub := strings.Trim(strings.TrimSpace(proj.RootDir), "/\\"); sub != "" {
		workDir = filepath.Join(srcDir, filepath.FromSlash(sub))
		if _, err := os.Stat(workDir); err != nil {
			return fmt.Errorf("子目录不存在: %s", proj.RootDir)
		}
	}

	// 4. Detect framework
	fw := strings.TrimSpace(proj.Framework)
	if fw == "" || fw == "auto" {
		fw = DetectFramework(workDir)
		e.appendLog(dep, fmt.Sprintf("🔍 自动识别项目类型: %s", fw))
	} else {
		e.appendLog(dep, fmt.Sprintf("⚙️ 使用指定构建类型: %s", fw))
	}
	dep.DetectedType = fw
	_ = e.store.UpdateDeployment(dep)

	// 5. Execute pipeline by type
	switch fw {
	case "docker":
		return e.deployDocker(ctx, proj, dep, workDir)
	case "node_server":
		return e.deployNodeServer(ctx, proj, dep, workDir)
	case "node_static":
		return e.deployNodeStatic(ctx, proj, dep, workDir)
	case "php":
		return e.deployPHP(ctx, proj, dep, workDir)
	case "static":
		return e.deployStatic(ctx, proj, dep, workDir)
	default:
		return fmt.Errorf("不支持的构建类型: %s", fw)
	}
}

// DetectFramework inspects project files to determine the best build strategy.
func DetectFramework(workDir string) string {
	if fileExists(filepath.Join(workDir, "Dockerfile")) {
		return "docker"
	}
	pkgPath := filepath.Join(workDir, "package.json")
	if data, err := os.ReadFile(pkgPath); err == nil {
		var pkg struct {
			Main         string            `json:"main"`
			Scripts      map[string]string `json:"scripts"`
			Dependencies map[string]string `json:"dependencies"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			serverDeps := []string{"express", "koa", "fastify", "@nestjs/core", "hono", "next", "nuxt", "@hapi/hapi", "restify", "egg", "midway"}
			hasServerDep := false
			for _, dep := range serverDeps {
				if pkg.Dependencies[dep] != "" {
					hasServerDep = true
					break
				}
			}
			hasBuild := strings.TrimSpace(pkg.Scripts["build"]) != ""
			hasStart := strings.TrimSpace(pkg.Scripts["start"]) != ""
			hasMain := strings.TrimSpace(pkg.Main) != ""

			if hasServerDep && (hasStart || hasMain || !hasBuild) {
				return "node_server"
			}
			if hasBuild {
				return "node_static"
			}
			return "node_server"
		}
	}
	if fileExists(filepath.Join(workDir, "composer.json")) ||
		fileExists(filepath.Join(workDir, "index.php")) ||
		fileExists(filepath.Join(workDir, "public", "index.php")) {
		return "php"
	}
	return "static"
}

func detectNodeStartCmd(workDir, customStart string) string {
	if s := strings.TrimSpace(customStart); s != "" {
		return s
	}
	pkgPath := filepath.Join(workDir, "package.json")
	if data, err := os.ReadFile(pkgPath); err == nil {
		var pkg struct {
			Main    string            `json:"main"`
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			if strings.TrimSpace(pkg.Scripts["start"]) != "" {
				switch {
				case fileExists(filepath.Join(workDir, "pnpm-lock.yaml")):
					return "pnpm start"
				case fileExists(filepath.Join(workDir, "yarn.lock")):
					return "yarn start"
				default:
					return "npm start"
				}
			}
			if m := strings.TrimSpace(pkg.Main); m != "" {
				return "node " + m
			}
		}
	}
	for _, cand := range []string{"app.js", "server.js", "index.js"} {
		if fileExists(filepath.Join(workDir, cand)) {
			return "node " + cand
		}
	}
	return "node index.js"
}

func renderNodeServerDockerfile(workDir string, proj *store.GitProject) (dockerfile, startCmd string) {
	installCmd := strings.TrimSpace(proj.InstallCmd)
	if installCmd == "" {
		switch {
		case fileExists(filepath.Join(workDir, "pnpm-lock.yaml")):
			installCmd = "corepack enable && pnpm install --frozen-lockfile"
		case fileExists(filepath.Join(workDir, "yarn.lock")):
			installCmd = "corepack enable && yarn install --frozen-lockfile"
		case fileExists(filepath.Join(workDir, "package-lock.json")):
			installCmd = "npm ci"
		default:
			installCmd = "npm install"
		}
	}

	buildCmd := strings.TrimSpace(proj.BuildCmd)
	if buildCmd == "" {
		if data, err := os.ReadFile(filepath.Join(workDir, "package.json")); err == nil {
			var pkg struct {
				Scripts map[string]string `json:"scripts"`
			}
			if json.Unmarshal(data, &pkg) == nil && strings.TrimSpace(pkg.Scripts["build"]) != "" {
				switch {
				case fileExists(filepath.Join(workDir, "pnpm-lock.yaml")):
					buildCmd = "pnpm run build"
				case fileExists(filepath.Join(workDir, "yarn.lock")):
					buildCmd = "yarn build"
				default:
					buildCmd = "npm run build"
				}
			}
		}
	}

	startCmd = detectNodeStartCmd(workDir, proj.StartCmd)
	port := proj.ContainerPort
	if port <= 0 {
		port = 3000
	}

	var b strings.Builder
	b.WriteString("# Auto-generated by YiPanel (zero-Dockerfile Node.js server build)\n")
	b.WriteString("FROM node:22-bookworm-slim\n")
	b.WriteString("WORKDIR /app\n")
	b.WriteString("ENV NODE_ENV=production TZ=Asia/Shanghai\n")
	b.WriteString("COPY package*.json ./\n")
	if fileExists(filepath.Join(workDir, "pnpm-lock.yaml")) {
		b.WriteString("COPY pnpm-lock.yaml ./\n")
	}
	if fileExists(filepath.Join(workDir, "yarn.lock")) {
		b.WriteString("COPY yarn.lock ./\n")
	}
	fmt.Fprintf(&b, "RUN %s\n", installCmd)
	b.WriteString("COPY . .\n")
	if buildCmd != "" {
		fmt.Fprintf(&b, "RUN %s\n", buildCmd)
	}
	fmt.Fprintf(&b, "EXPOSE %d\n", port)
	fmt.Fprintf(&b, "CMD [\"sh\", \"-c\", %q]\n", startCmd)
	return b.String(), startCmd
}

func (e *Engine) deployNodeServer(ctx context.Context, proj *store.GitProject, dep *store.Deployment, workDir string) error {
	if !e.docker.Info(ctx).Available || !commandExists("docker") {
		return errors.New("Node.js 后端常驻服务需要 Docker 运行环境（当前本机未检测到 Docker，请部署到 Linux VPS 后执行）")
	}
	if err := e.docker.EnsureNetwork(ctx); err != nil {
		return err
	}

	dfContent, startCmd := renderNodeServerDockerfile(workDir, proj)
	dfPath := filepath.Join(workDir, ".ypanel.Dockerfile")
	if err := os.WriteFile(dfPath, []byte(dfContent), 0o644); err != nil {
		return err
	}
	defer os.Remove(dfPath)

	imageTag := fmt.Sprintf("ypanel-app-%d:d%d", proj.ID, dep.ID)
	e.appendLog(dep, fmt.Sprintf("🐳 自动生成 Node 22 (Debian glibc) 构建配置，启动命令: %s", startCmd))
	e.appendLog(dep, fmt.Sprintf("🔨 开始构建镜像 %s ...", imageTag))

	buildArgs := []string{"build", "-f", dfPath, "-t", imageTag}
	for _, ev := range proj.EnvVars {
		if strings.TrimSpace(ev.Key) != "" {
			buildArgs = append(buildArgs, "--build-arg", ev.Key+"="+ev.Value)
		}
	}
	buildArgs = append(buildArgs, workDir)
	if err := e.runCmdStream(ctx, dep, workDir, nil, "docker", buildArgs...); err != nil {
		return fmt.Errorf("Node 后端镜像构建失败: %w", err)
	}
	dep.ReleasePath = imageTag
	return e.activateDockerImage(ctx, proj, dep, imageTag)
}

func (e *Engine) deployStatic(ctx context.Context, proj *store.GitProject, dep *store.Deployment, workDir string) error {
	srcOut := workDir
	if outSub := strings.Trim(strings.TrimSpace(proj.OutputDir), "/\\"); outSub != "" {
		cand := filepath.Join(workDir, filepath.FromSlash(outSub))
		if dirExists(cand) {
			srcOut = cand
		}
	}
	baseDir := filepath.Join(e.cfg.SitesWWWDir(), fmt.Sprintf("git-%d", proj.ID))
	releaseDir := filepath.Join(baseDir, "releases", releaseFolderName(dep))
	e.appendLog(dep, "📦 正在生成静态发布版本...")
	if err := copyDirClean(srcOut, releaseDir); err != nil {
		return err
	}
	dep.ReleasePath = releaseDir
	if err := switchCurrentLink(baseDir, releaseDir); err != nil {
		return err
	}
	pruneOldReleases(filepath.Join(baseDir, "releases"), maxKeptReleases)
	e.appendLog(dep, "⚡ 已原子切换 current 软链")
	return e.syncLinkedSite(proj, "static", baseDir, releaseDir, "")
}

func (e *Engine) deployNodeStatic(ctx context.Context, proj *store.GitProject, dep *store.Deployment, workDir string) error {
	// Write .env file for Vite / Next / React build-time variables
	if len(proj.EnvVars) > 0 {
		if err := writeEnvFile(filepath.Join(workDir, ".env"), proj.EnvVars); err != nil {
			return err
		}
		e.appendLog(dep, fmt.Sprintf("🔐 已注入 %d 项环境变量至 .env", len(proj.EnvVars)))
	}

	installCmd := strings.TrimSpace(proj.InstallCmd)
	buildCmd := strings.TrimSpace(proj.BuildCmd)
	if installCmd == "" {
		switch {
		case fileExists(filepath.Join(workDir, "pnpm-lock.yaml")):
			installCmd = "corepack enable && pnpm install --frozen-lockfile"
		case fileExists(filepath.Join(workDir, "yarn.lock")):
			installCmd = "corepack enable && yarn install --frozen-lockfile"
		case fileExists(filepath.Join(workDir, "package-lock.json")):
			installCmd = "npm ci"
		default:
			installCmd = "npm install"
		}
	}
	if buildCmd == "" {
		switch {
		case fileExists(filepath.Join(workDir, "pnpm-lock.yaml")):
			buildCmd = "pnpm run build"
		case fileExists(filepath.Join(workDir, "yarn.lock")):
			buildCmd = "yarn build"
		default:
			buildCmd = "npm run build"
		}
	}

	useCN := false
	if mm, err := e.store.GetSetting("mirror_mode"); err == nil && strings.EqualFold(strings.TrimSpace(mm), "cn") {
		useCN = true
	}

	fullShell := installCmd + " && " + buildCmd
	dockerInfo := e.docker.Info(ctx)
	if dockerInfo.Available && commandExists("docker") {
		e.appendLog(dep, fmt.Sprintf("🐳 使用临时 node:22-alpine 容器构建 (内存上限 1024MB): %s", fullShell))
		args := []string{
			"run", "--rm",
			"--memory", "1024m",
			"-v", workDir + ":/work",
			"-v", "ypanel_node_cache:/root/.cache",
			"-w", "/work",
			"-e", "CI=true",
		}
		if useCN {
			args = append(args, "-e", "NPM_CONFIG_REGISTRY=https://registry.npmmirror.com")
		}
		for _, ev := range proj.EnvVars {
			if strings.TrimSpace(ev.Key) != "" {
				args = append(args, "-e", ev.Key+"="+ev.Value)
			}
		}
		args = append(args, "node:22-alpine", "sh", "-c", fullShell)
		if err := e.runCmdStream(ctx, dep, workDir, nil, "docker", args...); err != nil {
			return fmt.Errorf("前端构建失败: %w", err)
		}
	} else {
		e.appendLog(dep, fmt.Sprintf("🛠️ 本地模式执行构建: %s", fullShell))
		envList := os.Environ()
		if useCN {
			envList = append(envList, "NPM_CONFIG_REGISTRY=https://registry.npmmirror.com")
		}
		for _, ev := range proj.EnvVars {
			if strings.TrimSpace(ev.Key) != "" {
				envList = append(envList, ev.Key+"="+ev.Value)
			}
		}
		var err error
		if runtime.GOOS == "windows" {
			// On Windows, strip corepack enable if pnpm is already installed
			winCmd := strings.ReplaceAll(fullShell, "corepack enable && ", "")
			err = e.runCmdStream(ctx, dep, workDir, envList, "cmd", "/C", winCmd)
		} else {
			err = e.runCmdStream(ctx, dep, workDir, envList, "sh", "-c", fullShell)
		}
		if err != nil {
			return fmt.Errorf("前端构建失败: %w", err)
		}
	}

	// Locate build output directory
	outName := strings.Trim(strings.TrimSpace(proj.OutputDir), "/\\")
	candidates := []string{}
	if outName != "" {
		candidates = append(candidates, outName)
	}
	candidates = append(candidates, "dist", "build", "out", ".output/public")
	var outDir string
	for _, c := range candidates {
		p := filepath.Join(workDir, filepath.FromSlash(c))
		if dirExists(p) {
			outDir = p
			break
		}
	}
	if outDir == "" {
		return fmt.Errorf("未找到构建输出目录（已检查: %s）", strings.Join(candidates, ", "))
	}

	baseDir := filepath.Join(e.cfg.SitesWWWDir(), fmt.Sprintf("git-%d", proj.ID))
	releaseDir := filepath.Join(baseDir, "releases", releaseFolderName(dep))
	e.appendLog(dep, fmt.Sprintf("📦 正在发布构建产物 (%s)...", filepath.Base(outDir)))
	if err := copyDirClean(outDir, releaseDir); err != nil {
		return err
	}
	dep.ReleasePath = releaseDir
	if err := switchCurrentLink(baseDir, releaseDir); err != nil {
		return err
	}
	pruneOldReleases(filepath.Join(baseDir, "releases"), maxKeptReleases)
	e.appendLog(dep, "⚡ 已原子切换静态发布目录")
	return e.syncLinkedSite(proj, "node_static", baseDir, releaseDir, "")
}

func (e *Engine) deployPHP(ctx context.Context, proj *store.GitProject, dep *store.Deployment, workDir string) error {
	baseDir := filepath.Join(e.cfg.SitesWWWDir(), fmt.Sprintf("git-%d", proj.ID))
	releaseDir := filepath.Join(baseDir, "releases", releaseFolderName(dep))
	e.appendLog(dep, "📦 正在打包 PHP 发布目录...")
	if err := copyDirClean(workDir, releaseDir); err != nil {
		return err
	}
	if len(proj.EnvVars) > 0 {
		if err := writeEnvFile(filepath.Join(releaseDir, ".env"), proj.EnvVars); err != nil {
			return err
		}
		e.appendLog(dep, fmt.Sprintf("🔐 已写入 %d 项环境变量至 .env", len(proj.EnvVars)))
	}

	if cmdStr := strings.TrimSpace(proj.InstallCmd); cmdStr != "" && e.docker.Info(ctx).Available && commandExists("docker") {
		e.appendLog(dep, fmt.Sprintf("🎼 运行 PHP 依赖安装: %s", cmdStr))
		if err := e.runCmdStream(ctx, dep, releaseDir, nil, "docker",
			"run", "--rm", "--memory", "512m",
			"-v", releaseDir+":/app", "-w", "/app",
			"composer:2", "sh", "-c", cmdStr,
		); err != nil {
			return fmt.Errorf("PHP 依赖安装失败: %w", err)
		}
	}

	dep.ReleasePath = releaseDir
	if err := switchCurrentLink(baseDir, releaseDir); err != nil {
		return err
	}
	pruneOldReleases(filepath.Join(baseDir, "releases"), maxKeptReleases)

	phpVer := strings.TrimSpace(proj.PHPVersion)
	if strings.HasPrefix(phpVer, "stack:") {
		stackName := strings.TrimPrefix(phpVer, "stack:")
		e.appendLog(dep, fmt.Sprintf("⚡ 已原子切换 PHP 站点目录（绑定环境栈: %s）", stackName))
	} else {
		if phpVer == "" {
			phpVer = "8.2"
		}
		if e.docker.Info(ctx).Available {
			_ = e.docker.EnsurePHPRuntime(ctx, phpVer)
		}
		e.appendLog(dep, fmt.Sprintf("⚡ 已原子切换 PHP %s 站点目录", phpVer))
	}
	return e.syncLinkedSite(proj, "php", baseDir, releaseDir, "")
}

func (e *Engine) deployDocker(ctx context.Context, proj *store.GitProject, dep *store.Deployment, workDir string) error {
	if !e.docker.Info(ctx).Available || !commandExists("docker") {
		return errors.New("当前宿主机未检测到 Docker，无法执行 Dockerfile 构建（请部署到 Linux VPS 后使用）")
	}
	if err := e.docker.EnsureNetwork(ctx); err != nil {
		return err
	}
	imageTag := fmt.Sprintf("ypanel-app-%d:d%d", proj.ID, dep.ID)
	e.appendLog(dep, fmt.Sprintf("🐳 开始构建镜像 %s ...", imageTag))
	buildArgs := []string{"build", "-t", imageTag}
	for _, ev := range proj.EnvVars {
		if strings.TrimSpace(ev.Key) != "" {
			buildArgs = append(buildArgs, "--build-arg", ev.Key+"="+ev.Value)
		}
	}
	buildArgs = append(buildArgs, workDir)
	if err := e.runCmdStream(ctx, dep, workDir, nil, "docker", buildArgs...); err != nil {
		return fmt.Errorf("docker build 失败: %w", err)
	}
	dep.ReleasePath = imageTag
	return e.activateDockerImage(ctx, proj, dep, imageTag)
}

func (e *Engine) activateDockerImage(ctx context.Context, proj *store.GitProject, dep *store.Deployment, imageTag string) error {
	if err := e.docker.EnsureNetwork(ctx); err != nil {
		return err
	}
	newContainer := fmt.Sprintf("ypanel-app-%d-d%d", proj.ID, dep.ID)
	port := proj.ContainerPort
	if port <= 0 {
		port = 3000
	}

	memMB := proj.MemLimitMB
	if memMB < 64 {
		memMB = 512
	}
	e.appendLog(dep, fmt.Sprintf("🚀 启动新版本容器 %s (端口 %d, 内存上限 %dMB)...", newContainer, port, memMB))
	runArgs := []string{
		"run", "-d",
		"--name", newContainer,
		"--network", docker.NetworkName,
		"--restart", "unless-stopped",
		"--memory", fmt.Sprintf("%dm", memMB),
		"--log-opt", "max-size=20m",
		"--log-opt", "max-file=3",
		"-e", "TZ=Asia/Shanghai",
		"-e", fmt.Sprintf("PORT=%d", port),
	}
	for _, vm := range proj.Volumes {
		hp := strings.TrimSpace(vm.HostPath)
		cp := strings.TrimSpace(vm.ContainerPath)
		if hp == "" || cp == "" {
			continue
		}
		if !filepath.IsAbs(hp) {
			hp = filepath.Join(e.cfg.AppsDir(), fmt.Sprintf("git-%d", proj.ID), filepath.Clean(filepath.FromSlash(strings.TrimLeft(hp, "/"))))
		}
		if !vm.ReadOnly {
			_ = os.MkdirAll(hp, 0o755)
		}
		spec := hp + ":" + cp
		if vm.ReadOnly {
			spec += ":ro"
		}
		runArgs = append(runArgs, "-v", spec)
		e.appendLog(dep, fmt.Sprintf("💾 挂载持久化卷: %s", spec))
	}

	var envFile string
	if len(proj.EnvVars) > 0 {
		envFile = filepath.Join(e.cfg.BuildsDir(), fmt.Sprintf(".env-d%d", dep.ID))
		if err := writeEnvFile(envFile, proj.EnvVars); err != nil {
			return err
		}
		defer os.Remove(envFile)
		runArgs = append(runArgs, "--env-file", envFile)
	}
	runArgs = append(runArgs, imageTag)

	if err := e.runCmdStream(ctx, dep, e.cfg.BuildsDir(), nil, "docker", runArgs...); err != nil {
		return fmt.Errorf("启动新容器失败: %w", err)
	}

	// Brief startup health verification
	time.Sleep(2 * time.Second)
	state, _ := captureCmd(e.cfg.BuildsDir(), "docker", "inspect", "-f", "{{.State.Running}}", newContainer)
	if strings.TrimSpace(state) != "true" {
		logs, _ := captureCmd(e.cfg.BuildsDir(), "docker", "logs", "--tail", "30", newContainer)
		e.appendLog(dep, "容器启动异常日志:\n"+logs)
		_ = exec.Command("docker", "rm", "-f", newContainer).Run()
		return errors.New("新容器启动后异常退出，已保留旧版本在线，未切换流量")
	}

	upstream := fmt.Sprintf("%s:%d", newContainer, port)
	e.appendLog(dep, fmt.Sprintf("🔄 蓝绿切流：更新 Caddy 上游至 %s ...", upstream))
	if err := e.syncLinkedSite(proj, "docker", "", "", upstream); err != nil {
		_ = exec.Command("docker", "rm", "-f", newContainer).Run()
		return fmt.Errorf("Caddy 切流失败: %w", err)
	}

	// Retire previous container
	oldContainer := strings.TrimSpace(proj.ActiveContainer)
	proj.ActiveContainer = newContainer
	_ = e.store.UpdateGitProject(proj)
	if oldContainer != "" && oldContainer != newContainer {
		e.appendLog(dep, fmt.Sprintf("🧹 下线旧版本容器: %s", oldContainer))
		_ = exec.Command("docker", "rm", "-f", oldContainer).Run()
	}
	return nil
}

func (e *Engine) syncLinkedSite(proj *store.GitProject, detectedType, baseDir, releaseDir, dockerUpstream string) error {
	if proj.SiteID <= 0 {
		return nil
	}
	st, err := e.store.GetSite(proj.SiteID)
	if err != nil {
		return nil
	}

	switch detectedType {
	case "docker", "node_server":
		st.Type = store.SiteTypeProxy
		st.Config.Upstreams = []string{dockerUpstream}
	case "php":
		st.Type = store.SiteTypePHP
		st.Config.RootDir = fmt.Sprintf("git-%d", proj.ID)
		if dirExists(filepath.Join(releaseDir, "public")) {
			st.Config.PublicSubdir = "current/public"
		} else {
			st.Config.PublicSubdir = "current"
		}
		if strings.HasPrefix(proj.PHPVersion, "stack:") {
			sn := strings.TrimPrefix(proj.PHPVersion, "stack:")
			st.Config.StackName = sn
			st.Config.PHPUpstream = "ypanel-php-" + sn + ":9000"
			st.Config.PHPVersion = "8.2"
		} else if proj.PHPVersion != "" {
			st.Config.StackName = ""
			st.Config.PHPUpstream = ""
			st.Config.PHPVersion = proj.PHPVersion
		}
		if proj.RewritePreset != "" {
			st.Config.RewritePreset = proj.RewritePreset
		}
		st.Config.BlockSensitive = true
	default: // static or node_static
		st.Type = store.SiteTypeStatic
		st.Config.RootDir = fmt.Sprintf("git-%d", proj.ID)
		st.Config.PublicSubdir = "current"
		if detectedType == "node_static" {
			st.Config.SPAMode = true
		}
		st.Config.BlockSensitive = true
	}

	if err := e.store.UpdateSite(st); err != nil {
		return err
	}
	allSites, _ := e.store.ListSites()
	acmeEmail, _ := e.store.GetSetting("acme_email")
	_, err = e.caddy.SyncAll(allSites, acmeEmail)
	return err
}

// --- Log persistence & live SSE subscription ---

func (e *Engine) appendLog(dep *store.Deployment, msg string) {
	if dep.LogPath == "" {
		return
	}
	ts := time.Now().Format("15:04:05")
	for _, rawLine := range strings.Split(strings.TrimRight(msg, "\r\n"), "\n") {
		line := fmt.Sprintf("[%s] %s", ts, strings.TrimRight(rawLine, "\r"))
		if f, err := os.OpenFile(dep.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
		e.broadcast(dep.ID, line)
	}
}

func (e *Engine) broadcast(deployID int64, line string) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	for ch := range e.subs[deployID] {
		select {
		case ch <- line:
		default:
		}
	}
}

func (e *Engine) closeSubscribers(deployID int64) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	for ch := range e.subs[deployID] {
		close(ch)
	}
	delete(e.subs, deployID)
}

func (e *Engine) ReadDeployLogs(dep *store.Deployment) []string {
	if dep.LogPath == "" {
		return []string{}
	}
	f, err := os.Open(dep.LogPath)
	if err != nil {
		return []string{}
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

func (e *Engine) SubscribeLogs(deployID int64) (chan string, func()) {
	ch := make(chan string, 128)
	e.subMu.Lock()
	if e.subs[deployID] == nil {
		e.subs[deployID] = make(map[chan string]struct{})
	}
	e.subs[deployID][ch] = struct{}{}
	e.subMu.Unlock()

	unsub := func() {
		e.subMu.Lock()
		if m := e.subs[deployID]; m != nil {
			delete(m, ch)
		}
		e.subMu.Unlock()
	}
	return ch, unsub
}

// --- Command & FS Helpers ---

func (e *Engine) runCmdStream(ctx context.Context, dep *store.Deployment, dir string, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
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
			e.appendLog(dep, sc.Text())
		}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-done
	_ = pr.Close()
	return waitErr
}

func captureCmd(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func switchCurrentLink(baseDir, releaseDir string) error {
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return err
	}
	curPath := filepath.Join(baseDir, "current")
	if runtime.GOOS != "windows" {
		// If current is a placeholder real directory (created before first deploy), remove it once so symlink rename succeeds.
		if info, err := os.Lstat(curPath); err == nil && info.IsDir() {
			if err := os.RemoveAll(curPath); err != nil {
				return err
			}
		}
		tmpLink := filepath.Join(baseDir, fmt.Sprintf(".current-tmp-%d", time.Now().UnixNano()))
		relTarget, err := filepath.Rel(baseDir, releaseDir)
		if err != nil {
			relTarget = releaseDir
		}
		if err := os.Symlink(relTarget, tmpLink); err != nil {
			return err
		}
		if err := os.Rename(tmpLink, curPath); err != nil {
			_ = os.Remove(tmpLink)
			return err
		}
		return nil
	}
	// Windows dev fallback: refresh current directory copy cleanly
	_ = os.RemoveAll(curPath)
	return copyDirClean(releaseDir, curPath)
}

func pruneOldReleases(releasesDir string, keep int) {
	entries, err := os.ReadDir(releasesDir)
	if err != nil || len(entries) <= keep {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var list []item
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			list = append(list, item{name: e.Name(), mod: info.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	for i := keep; i < len(list); i++ {
		_ = os.RemoveAll(filepath.Join(releasesDir, list[i].name))
	}
}

func copyDirClean(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		info, _ := d.Info()
		mode := fs.FileMode(0o644)
		if info != nil {
			mode = info.Mode()
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		_, cpErr := io.Copy(out, in)
		closeErr := out.Close()
		if cpErr != nil {
			return cpErr
		}
		return closeErr
	})
}

func writeEnvFile(path string, vars []store.EnvVar) error {
	var b strings.Builder
	for _, ev := range vars {
		k := strings.TrimSpace(ev.Key)
		if k == "" {
			continue
		}
		fmt.Fprintf(&b, "%s=%s\n", k, ev.Value)
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func releaseFolderName(dep *store.Deployment) string {
	sha := dep.CommitSHA
	if sha == "" {
		sha = "head"
	}
	return fmt.Sprintf("d%d-%s", dep.ID, sha)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
