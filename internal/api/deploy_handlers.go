package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"ypanel/internal/auth"
	"ypanel/internal/deploy"
	"ypanel/internal/github"
	"ypanel/internal/store"
)

type gitProjectRequest struct {
	Name           string         `json:"name"`
	RepoURL        string         `json:"repo_url"`
	Branch         string         `json:"branch"`
	RootDir        string         `json:"root_dir"`
	Framework      string         `json:"framework"`
	InstallCmd     string         `json:"install_cmd"`
	BuildCmd       string         `json:"build_cmd"`
	StartCmd       string         `json:"start_cmd"`
	OutputDir      string         `json:"output_dir"`
	ContainerPort  int                 `json:"container_port"`
	MemLimitMB     int                 `json:"mem_limit_mb"`
	Volumes        []store.VolumeMount `json:"volumes"`
	PHPVersion     string         `json:"php_version"`
	RewritePreset  string         `json:"rewrite_preset"`
	EnvVars        []store.EnvVar `json:"env_vars"`
	GitToken       string         `json:"git_token"`
	AutoDeploy     *bool          `json:"auto_deploy"`
	Domains        []string       `json:"domains"`
	TLSMode        store.TLSMode  `json:"tls_mode"`
	DeployNow      bool           `json:"deploy_now"`
	InstallWebhook bool           `json:"install_webhook"`
	PublicURL      string         `json:"public_url"`
}

func (s *Server) handleListGitProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.store.ListGitProjects()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	type projectView struct {
		*store.GitProject
		Site         *store.Site       `json:"site,omitempty"`
		LatestDeploy *store.Deployment `json:"latest_deploy,omitempty"`
	}

	out := make([]projectView, 0, len(projects))
	for _, p := range projects {
		item := projectView{GitProject: p}
		if p.SiteID > 0 {
			if st, err := s.store.GetSite(p.SiteID); err == nil {
				item.Site = st
			}
		}
		if deps, err := s.store.ListDeployments(p.ID, 1); err == nil && len(deps) > 0 {
			item.LatestDeploy = deps[0]
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

func (s *Server) handleCreateGitProject(w http.ResponseWriter, r *http.Request) {
	var req gitProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	repo := strings.TrimSpace(req.RepoURL)
	if repo == "" || (!strings.HasPrefix(repo, "http://") && !strings.HasPrefix(repo, "https://") && !strings.HasPrefix(repo, "git@")) {
		writeErr(w, http.StatusBadRequest, "请填写合法的 Git 仓库地址（https://... 或 git@...）")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		// Derive name from repo URL e.g. https://github.com/user/demo.git -> demo
		trim := strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")
		parts := strings.Split(trim, "/")
		name = parts[len(parts)-1]
		if name == "" {
			name = "git-project"
		}
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = "main"
	}
	fw := strings.TrimSpace(req.Framework)
	if fw == "" {
		fw = "auto"
	}
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		outDir = "dist"
	}
	port := req.ContainerPort
	if port <= 0 {
		port = 3000
	}
	phpVer := strings.TrimSpace(req.PHPVersion)
	if phpVer == "" {
		phpVer = "8.2"
	}
	rewrite := strings.TrimSpace(req.RewritePreset)
	if rewrite == "" {
		rewrite = "default"
	}
	autoDep := true
	if req.AutoDeploy != nil {
		autoDep = *req.AutoDeploy
	}

	var cleanDomains []string
	for _, d := range req.Domains {
		if t := strings.TrimSpace(strings.ToLower(d)); t != "" {
			cleanDomains = append(cleanDomains, t)
		}
	}

	proj := &store.GitProject{
		Name:          name,
		RepoURL:       repo,
		Branch:        branch,
		RootDir:       strings.TrimSpace(req.RootDir),
		Framework:     fw,
		InstallCmd:    strings.TrimSpace(req.InstallCmd),
		BuildCmd:      strings.TrimSpace(req.BuildCmd),
		StartCmd:      strings.TrimSpace(req.StartCmd),
		OutputDir:     outDir,
		ContainerPort: port,
		MemLimitMB:    req.MemLimitMB,
		Volumes:       cleanVolumes(req.Volumes),
		PHPVersion:    phpVer,
		RewritePreset: rewrite,
		EnvVars:       cleanEnvVars(req.EnvVars),
		GitToken:      strings.TrimSpace(req.GitToken),
		WebhookSecret: deploy.GenerateSecret(),
		AutoDeploy:    autoDep,
	}

	created, err := s.store.CreateGitProject(proj)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Auto-create & link a YiPanel Site if domains were specified
	if len(cleanDomains) > 0 {
		tlsMode := req.TLSMode
		if tlsMode == "" {
			tlsMode = store.TLSAuto
		}
		initType := store.SiteTypeStatic
		if fw == "php" {
			initType = store.SiteTypePHP
		} else if fw == "docker" || fw == "node_server" {
			initType = store.SiteTypeProxy
		}
		linkedSite, err := s.store.CreateSite(&store.Site{
			Name:    created.Name,
			Domains: cleanDomains,
			Type:    initType,
			Enabled: true,
			TLSMode: tlsMode,
			Config: store.SiteConfig{
				RootDir:        fmt.Sprintf("git-%d", created.ID),
				PublicSubdir:   "current",
				PHPVersion:     phpVer,
				RewritePreset:  rewrite,
				SPAMode:        fw == "node_static" || fw == "auto",
				BlockSensitive: true,
				Compression:    true,
				AccessLog:      true,
				Upstreams:      []string{fmt.Sprintf("127.0.0.1:%d", port)},
			},
			Remark: "Git 自动部署 (" + created.RepoURL + ")",
		})
		if err == nil {
			created.SiteID = linkedSite.ID
			_ = s.store.UpdateGitProject(created)
			allSites, _ := s.store.ListSites()
			_, _ = s.caddy.SyncAll(allSites, s.acmeEmail())
		}
	}

	s.store.AddAudit("git.create", created.Name, "ok", created.RepoURL, auth.ClientIP(r))

	webhookMsg := ""
	if req.InstallWebhook {
		pubURL := strings.TrimRight(strings.TrimSpace(req.PublicURL), "/")
		if pubURL != "" {
			_ = s.store.SetSetting("panel_public_url", pubURL)
		} else {
			pubURL, _ = s.store.GetSetting("panel_public_url")
			pubURL = strings.TrimRight(strings.TrimSpace(pubURL), "/")
		}
		tok := strings.TrimSpace(created.GitToken)
		if tok == "" {
			tok = s.githubToken()
		}
		if owner, repoName, ok := github.ParseOwnerRepo(created.RepoURL); ok && tok != "" && pubURL != "" {
			whURL := fmt.Sprintf("%s/api/webhooks/git/%d", pubURL, created.ID)
			if st, whErr := s.github.CreateWebhook(r.Context(), tok, owner, repoName, whURL, created.WebhookSecret); whErr == nil {
				webhookMsg = "已自动安装 GitHub Webhook (" + st + ")"
			} else {
				webhookMsg = "Webhook 自动安装跳过: " + whErr.Error()
			}
		}
	}

	var firstDeploy *store.Deployment
	if req.DeployNow {
		firstDeploy, _ = s.deploy.Trigger(created.ID, "manual")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"project":         created,
		"deployment":      firstDeploy,
		"webhook_message": webhookMsg,
	})
}

func (s *Server) handleUpdateGitProject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效项目 ID")
		return
	}
	existing, err := s.store.GetGitProject(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "项目不存在")
		return
	}
	var req gitProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	if v := strings.TrimSpace(req.Name); v != "" {
		existing.Name = v
	}
	if v := strings.TrimSpace(req.RepoURL); v != "" {
		existing.RepoURL = v
	}
	if v := strings.TrimSpace(req.Branch); v != "" {
		existing.Branch = v
	}
	existing.RootDir = strings.TrimSpace(req.RootDir)
	if v := strings.TrimSpace(req.Framework); v != "" {
		existing.Framework = v
	}
	existing.InstallCmd = strings.TrimSpace(req.InstallCmd)
	existing.BuildCmd = strings.TrimSpace(req.BuildCmd)
	existing.StartCmd = strings.TrimSpace(req.StartCmd)
	if v := strings.TrimSpace(req.OutputDir); v != "" {
		existing.OutputDir = v
	}
	if req.ContainerPort > 0 {
		existing.ContainerPort = req.ContainerPort
	}
	if req.MemLimitMB >= 64 {
		existing.MemLimitMB = req.MemLimitMB
	}
	if req.Volumes != nil {
		existing.Volumes = cleanVolumes(req.Volumes)
	}
	if v := strings.TrimSpace(req.PHPVersion); v != "" {
		existing.PHPVersion = v
	}
	if v := strings.TrimSpace(req.RewritePreset); v != "" {
		existing.RewritePreset = v
	}
	if req.EnvVars != nil {
		existing.EnvVars = cleanEnvVars(req.EnvVars)
	}
	if tok := strings.TrimSpace(req.GitToken); tok != "" && !strings.Contains(tok, "****") {
		existing.GitToken = tok
	}
	if req.AutoDeploy != nil {
		existing.AutoDeploy = *req.AutoDeploy
	}

	// Update linked site domains / TLS if supplied
	if len(req.Domains) > 0 {
		var cleanDomains []string
		for _, d := range req.Domains {
			if t := strings.TrimSpace(strings.ToLower(d)); t != "" {
				cleanDomains = append(cleanDomains, t)
			}
		}
		if len(cleanDomains) > 0 {
			if existing.SiteID > 0 {
				if st, err := s.store.GetSite(existing.SiteID); err == nil {
					st.Domains = cleanDomains
					if req.TLSMode != "" {
						st.TLSMode = req.TLSMode
					}
					_ = s.store.UpdateSite(st)
					allSites, _ := s.store.ListSites()
					_, _ = s.caddy.SyncAll(allSites, s.acmeEmail())
				}
			} else {
				tlsMode := req.TLSMode
				if tlsMode == "" {
					tlsMode = store.TLSAuto
				}
				if st, err := s.store.CreateSite(&store.Site{
					Name:    existing.Name,
					Domains: cleanDomains,
					Type:    store.SiteTypeStatic,
					Enabled: true,
					TLSMode: tlsMode,
					Config: store.SiteConfig{
						RootDir:        fmt.Sprintf("git-%d", existing.ID),
						PublicSubdir:   "current",
						SPAMode:        true,
						BlockSensitive: true,
						Compression:    true,
						AccessLog:      true,
					},
					Remark: "Git 自动部署 (" + existing.RepoURL + ")",
				}); err == nil {
					existing.SiteID = st.ID
					allSites, _ := s.store.ListSites()
					_, _ = s.caddy.SyncAll(allSites, s.acmeEmail())
				}
			}
		}
	}

	if err := s.store.UpdateGitProject(existing); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.AddAudit("git.update", existing.Name, "ok", existing.RepoURL, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"project": existing})
}

func (s *Server) handleDeleteGitProject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效项目 ID")
		return
	}
	existing, err := s.store.GetGitProject(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "项目不存在")
		return
	}

	// Stop managed Docker container if running
	if existing.ActiveContainer != "" {
		_ = exec.Command("docker", "rm", "-f", existing.ActiveContainer).Run()
	}

	// Optionally remove linked Caddy site
	if r.URL.Query().Get("delete_site") == "1" && existing.SiteID > 0 {
		_ = s.store.DeleteSite(existing.SiteID)
		allSites, _ := s.store.ListSites()
		_, _ = s.caddy.SyncAll(allSites, s.acmeEmail())
	}

	if err := s.store.DeleteGitProject(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.AddAudit("git.delete", existing.Name, "ok", existing.RepoURL, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTriggerDeploy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效项目 ID")
		return
	}
	dep, err := s.deploy.Trigger(id, "manual")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("git.deploy", fmt.Sprintf("project#%d", id), "ok", fmt.Sprintf("deploy#%d", dep.ID), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"deployment": dep})
}

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效项目 ID")
		return
	}
	list, err := s.store.ListDeployments(id, 30)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": list})
}

func (s *Server) handleDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效部署 ID")
		return
	}
	dep, err := s.store.GetDeployment(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "部署记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deployment": dep,
		"lines":      s.deploy.ReadDeployLogs(dep),
	})
}

func (s *Server) handleDeploymentLogsStream(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效部署 ID")
		return
	}
	dep, err := s.store.GetDeployment(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "部署记录不存在")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Subscribe BEFORE reading existing lines so nothing in flight is missed
	subCh, unsub := s.deploy.SubscribeLogs(dep.ID)
	defer unsub()

	existing := s.deploy.ReadDeployLogs(dep)
	for _, l := range existing {
		b, _ := json.Marshal(l)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	}
	flusher.Flush()

	// If already finished, send done event immediately
	fresh, _ := s.store.GetDeployment(dep.ID)
	if fresh != nil && fresh.Status != "queued" && fresh.Status != "building" {
		b, _ := json.Marshal(fresh)
		_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
		flusher.Flush()
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-subCh:
			if !open {
				finalDep, _ := s.store.GetDeployment(dep.ID)
				b, _ := json.Marshal(finalDep)
				_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
				flusher.Flush()
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleRollbackDeployment(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效部署 ID")
		return
	}
	dep, err := s.deploy.Rollback(id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("git.rollback", fmt.Sprintf("deploy#%d", id), "ok", dep.CommitMsg, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"deployment": dep})
}

// handleGitHubWebhook is publicly reachable (bypasses Safe Entrance & Cookie auth) and verified via HMAC-SHA256.
func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	proj, err := s.store.GetGitProject(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	sig := r.Header.Get("X-Hub-Signature-256")
	if !deploy.VerifyGitHubSignature(proj.WebhookSecret, body, sig) {
		s.store.AddAudit("webhook.git", proj.Name, "fail", "HMAC 签名校验失败", auth.ClientIP(r))
		writeErr(w, http.StatusUnauthorized, "invalid signature")
		return
	}

	event := r.Header.Get("X-GitHub-Event")
	if event == "ping" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "event": "ping", "project": proj.Name})
		return
	}
	if event != "push" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": event})
		return
	}
	if !proj.AutoDeploy {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": "auto_deploy disabled"})
		return
	}

	var payload struct {
		Ref string `json:"ref"`
	}
	_ = json.Unmarshal(body, &payload)
	expectedRef := "refs/heads/" + proj.Branch
	if payload.Ref != "" && payload.Ref != expectedRef {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": "branch mismatch: " + payload.Ref})
		return
	}

	dep, err := s.deploy.Trigger(proj.ID, "webhook")
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	s.store.AddAudit("webhook.git", proj.Name, "ok", fmt.Sprintf("push -> deploy#%d", dep.ID), auth.ClientIP(r))
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "deployment_id": dep.ID})
}

func cleanEnvVars(in []store.EnvVar) []store.EnvVar {
	out := make([]store.EnvVar, 0, len(in))
	for _, ev := range in {
		k := strings.TrimSpace(ev.Key)
		if k == "" {
			continue
		}
		out = append(out, store.EnvVar{Key: k, Value: ev.Value})
	}
	return out
}

func cleanVolumes(in []store.VolumeMount) []store.VolumeMount {
	out := make([]store.VolumeMount, 0, len(in))
	for _, v := range in {
		h := strings.TrimSpace(v.HostPath)
		c := strings.TrimSpace(v.ContainerPath)
		if h == "" || c == "" || strings.Contains(h, "..") || strings.Contains(c, "..") {
			continue
		}
		if !strings.HasPrefix(c, "/") {
			c = "/" + c
		}
		out = append(out, store.VolumeMount{HostPath: h, ContainerPath: c, ReadOnly: v.ReadOnly})
	}
	return out
}
