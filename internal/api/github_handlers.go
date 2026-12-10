package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"ypanel/internal/auth"
	"ypanel/internal/github"
)

func (s *Server) githubToken() string {
	tok, _ := s.store.GetSetting("github_token")
	return strings.TrimSpace(tok)
}

func (s *Server) handleGitHubStatus(w http.ResponseWriter, r *http.Request) {
	tok := s.githubToken()
	clientID, _ := s.store.GetSetting("github_client_id")
	pubURL, _ := s.store.GetSetting("panel_public_url")

	var user *github.UserInfo
	if tok != "" {
		if raw, err := s.store.GetSetting("github_user_json"); err == nil && raw != "" {
			var u github.UserInfo
			if json.Unmarshal([]byte(raw), &u) == nil && u.Login != "" {
				user = &u
			}
		}
		if user == nil {
			if u, err := s.github.GetUser(r.Context(), tok); err == nil {
				user = u
				if b, err := json.Marshal(u); err == nil {
					_ = s.store.SetSetting("github_user_json", string(b))
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"connected":        tok != "" && user != nil,
		"client_id":        strings.TrimSpace(clientID),
		"user":             user,
		"panel_public_url": strings.TrimSpace(pubURL),
	})
}

func (s *Server) handleGitHubDeviceStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID string `json:"client_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	clientID := strings.TrimSpace(body.ClientID)
	if clientID == "" {
		clientID, _ = s.store.GetSetting("github_client_id")
		clientID = strings.TrimSpace(clientID)
	}
	if clientID == "" {
		writeErr(w, http.StatusBadRequest, "请先填写 GitHub OAuth App 的 Client ID")
		return
	}
	_ = s.store.SetSetting("github_client_id", clientID)

	res, err := s.github.StartDeviceFlow(r.Context(), clientID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGitHubDevicePoll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceCode string `json:"device_code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	clientID, _ := s.store.GetSetting("github_client_id")
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(body.DeviceCode) == "" {
		writeErr(w, http.StatusBadRequest, "缺少 device_code 或 client_id")
		return
	}

	poll, err := s.github.PollDeviceToken(r.Context(), clientID, body.DeviceCode)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if poll.Status != "authorized" {
		writeJSON(w, http.StatusOK, poll)
		return
	}

	user, err := s.github.GetUser(r.Context(), poll.AccessToken)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "获取 GitHub 用户信息失败: "+err.Error())
		return
	}
	_ = s.store.SetSetting("github_token", poll.AccessToken)
	if b, err := json.Marshal(user); err == nil {
		_ = s.store.SetSetting("github_user_json", string(b))
	}
	s.store.AddAudit("github.connect", "@"+user.Login, "ok", "通过 OAuth Device Flow 授权连接", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "authorized",
		"user":   user,
	})
}

func (s *Server) handleGitHubConnectToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	tok := strings.TrimSpace(body.Token)
	if tok == "" {
		writeErr(w, http.StatusBadRequest, "请填写 GitHub Personal Access Token")
		return
	}
	user, err := s.github.GetUser(r.Context(), tok)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	_ = s.store.SetSetting("github_token", tok)
	if b, err := json.Marshal(user); err == nil {
		_ = s.store.SetSetting("github_user_json", string(b))
	}
	s.store.AddAudit("github.connect", "@"+user.Login, "ok", "通过 PAT 授权连接", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleGitHubDisconnect(w http.ResponseWriter, r *http.Request) {
	_ = s.store.SetSetting("github_token", "")
	_ = s.store.SetSetting("github_user_json", "")
	s.store.AddAudit("github.disconnect", "github", "ok", "断开 GitHub 授权", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	tok := s.githubToken()
	if tok == "" {
		writeErr(w, http.StatusUnauthorized, "请先授权连接 GitHub 账号")
		return
	}
	repos, err := s.github.ListRepos(r.Context(), tok, r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) handleGitHubBranches(w http.ResponseWriter, r *http.Request) {
	tok := s.githubToken()
	if tok == "" {
		writeErr(w, http.StatusUnauthorized, "请先授权连接 GitHub 账号")
		return
	}
	owner := r.PathValue("owner")
	repo := r.PathValue("repo")
	branches, err := s.github.ListBranches(r.Context(), tok, owner, repo)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"branches": branches})
}

func (s *Server) handleInstallGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效项目 ID")
		return
	}
	proj, err := s.store.GetGitProject(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "项目不存在")
		return
	}

	var body struct {
		PublicURL string `json:"public_url"`
	}
	_ = decodeJSON(r, &body)
	pubURL := strings.TrimRight(strings.TrimSpace(body.PublicURL), "/")
	if pubURL != "" {
		_ = s.store.SetSetting("panel_public_url", pubURL)
	} else {
		pubURL, _ = s.store.GetSetting("panel_public_url")
		pubURL = strings.TrimRight(strings.TrimSpace(pubURL), "/")
	}

	tok := strings.TrimSpace(proj.GitToken)
	if tok == "" {
		tok = s.githubToken()
	}
	if tok == "" {
		writeErr(w, http.StatusUnauthorized, "请先授权连接 GitHub 账号")
		return
	}

	owner, repo, ok := github.ParseOwnerRepo(proj.RepoURL)
	if !ok {
		writeErr(w, http.StatusBadRequest, "仅 GitHub 仓库支持一键自动安装 Webhook，非 GitHub 仓库请手动复制下方 URL 与 Secret")
		return
	}

	webhookURL := fmt.Sprintf("%s/api/webhooks/git/%d", pubURL, proj.ID)
	st, err := s.github.CreateWebhook(r.Context(), tok, owner, repo, webhookURL, proj.WebhookSecret)
	if err != nil {
		s.store.AddAudit("github.webhook", proj.Name, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("github.webhook", proj.Name, "ok", st+": "+webhookURL, auth.ClientIP(r))
	msg := "已自动在 GitHub 仓库安装 Push Webhook"
	if st == "already_exists" {
		msg = "GitHub 仓库中已存在相同的 Webhook，无需重复安装"
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": st, "message": msg, "webhook_url": webhookURL})
}
