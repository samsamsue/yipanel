package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	httpClient *http.Client
	oauthBase  string
	apiBase    string
}

type DeviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type TokenPollResult struct {
	Status      string `json:"status"` // authorized | pending | slow_down | expired | denied
	AccessToken string `json:"-"`
	Scope       string `json:"scope,omitempty"`
	Interval    int    `json:"interval,omitempty"`
	ErrorDesc   string `json:"error_description,omitempty"`
}

type UserInfo struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	HTMLURL   string `json:"html_url"`
}

type Repo struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	CloneURL      string `json:"clone_url"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description"`
	Language      string `json:"language"`
	UpdatedAt     string `json:"updated_at"`
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 15 * time.Second},
		oauthBase:  "https://github.com",
		apiBase:    "https://api.github.com",
	}
}

// StartDeviceFlow initiates GitHub OAuth Device Flow (no callback domain or client secret required).
func (c *Client) StartDeviceFlow(ctx context.Context, clientID string) (*DeviceCodeResponse, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return nil, errors.New("请先填写 GitHub OAuth App 的 Client ID")
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("scope", "repo admin:repo_hook read:user")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.oauthBase+"/login/device/code", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "YiPanel/0.3")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 GitHub 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	var raw struct {
		DeviceCodeResponse
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("解析 GitHub 响应失败 (HTTP %d): %s", resp.StatusCode, string(body))
	}
	if raw.Error != "" {
		msg := raw.ErrorDescription
		if msg == "" {
			msg = raw.Error
		}
		return nil, fmt.Errorf("GitHub Device Flow 错误: %s（请确认已在 OAuth App 设置中勾选 Enable Device Flow）", msg)
	}
	if raw.DeviceCode == "" || raw.UserCode == "" {
		return nil, fmt.Errorf("GitHub 未返回设备验证码 (HTTP %d)", resp.StatusCode)
	}
	if raw.Interval <= 0 {
		raw.Interval = 5
	}
	return &raw.DeviceCodeResponse, nil
}

// PollDeviceToken checks whether the user has authorized the device code on github.com/login/device.
func (c *Client) PollDeviceToken(ctx context.Context, clientID, deviceCode string) (*TokenPollResult, error) {
	form := url.Values{}
	form.Set("client_id", strings.TrimSpace(clientID))
	form.Set("device_code", strings.TrimSpace(deviceCode))
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.oauthBase+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "YiPanel/0.3")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("轮询 GitHub 授权状态失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	var raw struct {
		AccessToken      string `json:"access_token"`
		Scope            string `json:"scope"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Interval         int    `json:"interval"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if raw.AccessToken != "" {
		return &TokenPollResult{
			Status:      "authorized",
			AccessToken: raw.AccessToken,
			Scope:       raw.Scope,
		}, nil
	}
	switch raw.Error {
	case "authorization_pending":
		return &TokenPollResult{Status: "pending"}, nil
	case "slow_down":
		iv := raw.Interval
		if iv <= 0 {
			iv = 10
		}
		return &TokenPollResult{Status: "slow_down", Interval: iv}, nil
	case "expired_token":
		return &TokenPollResult{Status: "expired", ErrorDesc: "验证码已过期，请重新获取"}, nil
	case "access_denied":
		return &TokenPollResult{Status: "denied", ErrorDesc: "你已取消 GitHub 授权"}, nil
	default:
		return nil, fmt.Errorf("GitHub 授权异常: %s %s", raw.Error, raw.ErrorDescription)
	}
}

func (c *Client) apiDo(ctx context.Context, token, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "YiPanel/0.3")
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

func (c *Client) GetUser(ctx context.Context, token string) (*UserInfo, error) {
	code, data, err := c.apiDo(ctx, token, http.MethodGet, "/user", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("GitHub Token 无效或已过期 (HTTP %d)", code)
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *Client) ListRepos(ctx context.Context, token, query string) ([]Repo, error) {
	code, data, err := c.apiDo(ctx, token, http.MethodGet, "/user/repos?affiliation=owner,collaborator,organization_member&sort=updated&per_page=100", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("拉取 GitHub 仓库列表失败 (HTTP %d)", code)
	}
	var repos []Repo
	if err := json.Unmarshal(data, &repos); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return repos, nil
	}
	filtered := make([]Repo, 0, len(repos))
	for _, r := range repos {
		if strings.Contains(strings.ToLower(r.FullName), q) || strings.Contains(strings.ToLower(r.Description), q) {
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}

func (c *Client) ListBranches(ctx context.Context, token, owner, repo string) ([]string, error) {
	path := fmt.Sprintf("/repos/%s/%s/branches?per_page=100", url.PathEscape(owner), url.PathEscape(repo))
	code, data, err := c.apiDo(ctx, token, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("拉取分支列表失败 (HTTP %d)", code)
	}
	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(raw))
	for _, b := range raw {
		out = append(out, b.Name)
	}
	return out, nil
}

// CreateWebhook idempotently creates a push webhook with HMAC-SHA256 secret on GitHub.
func (c *Client) CreateWebhook(ctx context.Context, token, owner, repo, webhookURL, secret string) (status string, err error) {
	u, parseErr := url.Parse(strings.TrimSpace(webhookURL))
	if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", errors.New("面板公网访问地址格式无效，请填写如 https://panel.yourdomain.com")
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return "", errors.New("GitHub 无法回调本机地址（127.0.0.1/localhost），请先填写面板的公网域名或公网 IP")
	}

	hooksPath := fmt.Sprintf("/repos/%s/%s/hooks", url.PathEscape(owner), url.PathEscape(repo))

	// Check if identical webhook already exists
	if code, data, err := c.apiDo(ctx, token, http.MethodGet, hooksPath, nil); err == nil && code == http.StatusOK {
		var existing []struct {
			Config struct {
				URL string `json:"url"`
			} `json:"config"`
		}
		if json.Unmarshal(data, &existing) == nil {
			for _, hk := range existing {
				if strings.TrimRight(hk.Config.URL, "/") == strings.TrimRight(webhookURL, "/") {
					return "already_exists", nil
				}
			}
		}
	}

	payload := map[string]any{
		"name":   "web",
		"active": true,
		"events": []string{"push"},
		"config": map[string]string{
			"url":          webhookURL,
			"content_type": "json",
			"secret":       secret,
			"insecure_ssl": "0",
		},
	}
	code, data, err := c.apiDo(ctx, token, http.MethodPost, hooksPath, payload)
	if err != nil {
		return "", err
	}
	if code == http.StatusCreated || code == http.StatusOK {
		return "created", nil
	}
	var ghErr struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &ghErr)
	if ghErr.Message != "" {
		return "", fmt.Errorf("创建 GitHub Webhook 失败 (%d): %s", code, ghErr.Message)
	}
	return "", fmt.Errorf("创建 GitHub Webhook 失败 (HTTP %d)", code)
}

var ghRepoRe = regexp.MustCompile(`^(?:https?://github\.com/|git@github\.com:)([^/]+)/([^/]+?)(?:\.git)?/?$`)

func ParseOwnerRepo(repoURL string) (owner, repo string, ok bool) {
	m := ghRepoRe.FindStringSubmatch(strings.TrimSpace(repoURL))
	if len(m) != 3 {
		return "", "", false
	}
	return m[1], m[2], true
}
