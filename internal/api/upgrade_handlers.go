package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ypanel/internal/auth"
)

// AppVersion is populated by cmd/ypanel/main.go at startup.
var AppVersion = "1.1.1"

const defaultUpdateRepo = "samsamsue/yipanel"

var validRepoRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$`)

type UpdateCheckResult struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	LatestTag      string `json:"latest_tag"`
	HasUpdate      bool   `json:"has_update"`
	ReleaseNotes   string `json:"release_notes"`
	PublishedAt    string `json:"published_at"`
	HTMLURL        string `json:"html_url"`
	Repo           string `json:"repo"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	AssetName      string `json:"asset_name"`
	AssetURL       string `json:"asset_url,omitempty"`
	ChecksumsURL   string `json:"checksums_url,omitempty"`
	CanSelfUpgrade bool   `json:"can_self_upgrade"`
	Message        string `json:"message,omitempty"`
}

type ghRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (s *Server) updateRepo(override string) string {
	r := strings.TrimSpace(override)
	if r == "" {
		if v, err := s.store.GetSetting("update_repo"); err == nil && strings.TrimSpace(v) != "" {
			r = strings.TrimSpace(v)
		}
	}
	if !validRepoRe.MatchString(r) {
		return defaultUpdateRepo
	}
	return r
}

func fetchLatestReleaseFromBase(ctx context.Context, apiBase, repo, tag string) (*ghRelease, int, error) {
	u := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(apiBase, "/"), repo)
	if strings.TrimSpace(tag) != "" {
		t := strings.TrimSpace(tag)
		if !strings.HasPrefix(t, "v") {
			t = "v" + t
		}
		u = fmt.Sprintf("%s/repos/%s/releases/tags/%s", strings.TrimRight(apiBase, "/"), repo, t)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "YiPanel/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, resp.StatusCode, err
	}
	return &rel, resp.StatusCode, nil
}

func buildUpdateCheckResult(rel *ghRelease, repo string) UpdateCheckResult {
	assetName := fmt.Sprintf("ypanel-linux-%s", runtime.GOARCH)
	cur := strings.TrimPrefix(strings.TrimSpace(AppVersion), "v")
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	res := UpdateCheckResult{
		CurrentVersion: cur,
		LatestVersion:  latest,
		LatestTag:      rel.TagName,
		HasUpdate:      compareSemver(latest, cur) > 0,
		ReleaseNotes:   rel.Body,
		PublishedAt:    rel.PublishedAt,
		HTMLURL:        rel.HTMLURL,
		Repo:           repo,
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		AssetName:      assetName,
		CanSelfUpgrade: runtime.GOOS == "linux",
	}
	for _, a := range rel.Assets {
		if a.Name == assetName {
			res.AssetURL = a.BrowserDownloadURL
		} else if a.Name == "SHA256SUMS" {
			res.ChecksumsURL = a.BrowserDownloadURL
		}
	}
	if res.AssetURL == "" {
		res.CanSelfUpgrade = false
		res.Message = fmt.Sprintf("该 Release 未包含 %s 二进制附件", assetName)
	}
	return res
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	repo := s.updateRepo(r.URL.Query().Get("repo"))
	rel, code, err := fetchLatestReleaseFromBase(r.Context(), "https://api.github.com", repo, "")
	if err != nil {
		if code == http.StatusNotFound {
			writeJSON(w, http.StatusOK, UpdateCheckResult{
				CurrentVersion: strings.TrimPrefix(AppVersion, "v"),
				LatestVersion:  strings.TrimPrefix(AppVersion, "v"),
				HasUpdate:      false,
				Repo:           repo,
				OS:             runtime.GOOS,
				Arch:           runtime.GOARCH,
				AssetName:      fmt.Sprintf("ypanel-linux-%s", runtime.GOARCH),
				CanSelfUpgrade: runtime.GOOS == "linux",
				Message:        "仓库尚未发布任何 GitHub Release 版本",
			})
			return
		}
		writeErr(w, http.StatusBadGateway, "检查 GitHub 最新版本失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, buildUpdateCheckResult(rel, repo))
}

func (s *Server) handleApplyUpdate(w http.ResponseWriter, r *http.Request) {
	if runtime.GOOS != "linux" {
		writeErr(w, http.StatusBadRequest, "一键在线升级仅支持 Linux 服务器环境")
		return
	}
	var body struct {
		Repo          string `json:"repo"`
		TargetVersion string `json:"target_version"`
		DownloadProxy string `json:"download_proxy"` // optional e.g. "https://ghfast.top/"
	}
	_ = decodeJSON(r, &body)

	repo := s.updateRepo(body.Repo)
	rel, _, err := fetchLatestReleaseFromBase(r.Context(), "https://api.github.com", repo, body.TargetVersion)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "获取 Release 信息失败："+err.Error())
		return
	}
	info := buildUpdateCheckResult(rel, repo)
	if info.AssetURL == "" {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("Release %s 中未找到 %s", info.LatestTag, info.AssetName))
		return
	}

	execPath, err := os.Executable()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "无法定位当前运行程序路径："+err.Error())
		return
	}
	if realPath, rErr := filepath.EvalSymlinks(execPath); rErr == nil {
		execPath = realPath
	}

	// 1. Pre-upgrade SQLite hot backup
	backupDir := filepath.Join(s.cfg.DataDir, "backups")
	_ = os.MkdirAll(backupDir, 0o755)
	dbBackup := filepath.Join(backupDir, fmt.Sprintf("pre-upgrade-%s-%s.db", strings.TrimPrefix(AppVersion, "v"), time.Now().Format("20060102-150405")))
	_ = s.store.BackupTo(dbBackup)

	// 2. Apply optional download proxy prefix cleanly
	wrapProxy := func(rawURL string) string {
		px := strings.TrimSpace(body.DownloadProxy)
		if px == "" {
			return rawURL
		}
		if !strings.HasPrefix(px, "https://") && !strings.HasPrefix(px, "http://") {
			return rawURL
		}
		if !strings.HasSuffix(px, "/") {
			px += "/"
		}
		return px + rawURL
	}

	// 3. Download binary into the same directory as execPath for atomic os.Rename
	dlClient := &http.Client{Timeout: 3 * time.Minute}
	tmpBin := filepath.Join(filepath.Dir(execPath), fmt.Sprintf(".ypanel.upgrade.%d", time.Now().UnixNano()))
	defer os.Remove(tmpBin)

	binHash, binSize, err := downloadFileWithSHA256(r.Context(), dlClient, wrapProxy(info.AssetURL), tmpBin)
	if err != nil {
		s.store.AddAudit("system.upgrade", info.LatestTag, "fail", "下载失败: "+err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadGateway, "下载新版二进制失败："+err.Error())
		return
	}
	if binSize < 1<<20 {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("下载的文件异常过小 (%d bytes)，已终止升级", binSize))
		return
	}
	// Verify Linux ELF magic bytes (\x7fELF)
	if f, oErr := os.Open(tmpBin); oErr == nil {
		hdr := make([]byte, 4)
		_, _ = io.ReadFull(f, hdr)
		_ = f.Close()
		if !bytes.Equal(hdr, []byte{0x7f, 'E', 'L', 'F'}) {
			writeErr(w, http.StatusBadRequest, "下载的文件不是有效的 Linux ELF 可执行程序，已拒绝覆盖")
			return
		}
	}

	// 4. Verify SHA256SUMS when published in release
	if info.ChecksumsURL != "" {
		sumsText, sErr := fetchSmallText(r.Context(), dlClient, wrapProxy(info.ChecksumsURL))
		if sErr != nil {
			s.store.AddAudit("system.upgrade", info.LatestTag, "fail", "拉取 SHA256SUMS 失败: "+sErr.Error(), auth.ClientIP(r))
			writeErr(w, http.StatusBadGateway, "拉取 SHA256SUMS 校验文件失败："+sErr.Error())
			return
		}
		if err := verifySHA256Sums(sumsText, info.AssetName, binHash); err != nil {
			s.store.AddAudit("system.upgrade", info.LatestTag, "fail", err.Error(), auth.ClientIP(r))
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := os.Chmod(tmpBin, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "设置可执行权限失败："+err.Error())
		return
	}

	// 5. Preserve current binary as .prev for automatic/manual rollback
	if curBytes, rErr := os.ReadFile(execPath); rErr == nil {
		_ = os.WriteFile(execPath+".prev", curBytes, 0o755)
	}

	// 6. Atomic swap
	if err := os.Rename(tmpBin, execPath); err != nil {
		s.store.AddAudit("system.upgrade", info.LatestTag, "fail", "替换二进制失败: "+err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusInternalServerError, "替换程序文件失败（请确认运行用户对二进制目录有写权限）："+err.Error())
		return
	}

	// 7. Trigger detached systemd restart (with auto-rollback on failed boot)
	restarting, _ := scheduleSelfRestart(execPath)
	s.store.AddAudit("system.upgrade", info.LatestTag, "ok",
		fmt.Sprintf("已从 v%s 升级至 %s（SHA256 校验通过，自动重启=%v）", info.CurrentVersion, info.LatestTag, restarting),
		auth.ClientIP(r))

	msg := fmt.Sprintf("已成功下载校验并替换为 %s，正在平滑重启面板进程（网站与容器零中断）...", info.LatestTag)
	if !restarting {
		msg = fmt.Sprintf("二进制已替换为 %s（当前非 systemd 托管模式，请手动重启 ypanel 进程以生效）", info.LatestTag)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"from_version":     info.CurrentVersion,
		"to_version":       info.LatestVersion,
		"restarting":       restarting,
		"db_backup":        filepath.Base(dbBackup),
		"sha256":           binHash,
		"message":          msg,
	})
}

func downloadFileWithSHA256(ctx context.Context, client *http.Client, rawURL, dstPath string) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", "YiPanel/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func fetchSmallText(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "YiPanel/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	return string(b), err
}

func verifySHA256Sums(sumsContent, targetFilename, actualHex string) error {
	for _, line := range strings.Split(sumsContent, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hashHex := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if name == targetFilename || filepath.Base(name) == targetFilename {
			if hashHex != strings.ToLower(actualHex) {
				return fmt.Errorf("SHA256 校验失败：期望 %s，实际 %s，已中止升级", hashHex[:16], actualHex[:16])
			}
			return nil
		}
	}
	return fmt.Errorf("SHA256SUMS 中未找到 %s 的校验条目", targetFilename)
}

func compareSemver(a, b string) int {
	parse := func(v string) ([3]int, string) {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		pre := ""
		if idx := strings.IndexByte(v, '-'); idx >= 0 {
			pre = v[idx+1:]
			v = v[:idx]
		}
		var nums [3]int
		parts := strings.Split(v, ".")
		for i := 0; i < 3 && i < len(parts); i++ {
			nums[i], _ = strconv.Atoi(parts[i])
		}
		return nums, pre
	}
	na, pa := parse(a)
	nb, pb := parse(b)
	for i := 0; i < 3; i++ {
		if na[i] > nb[i] {
			return 1
		}
		if na[i] < nb[i] {
			return -1
		}
	}
	if pa == pb {
		return 0
	}
	if pa == "" {
		return 1
	}
	if pb == "" {
		return -1
	}
	if pa > pb {
		return 1
	}
	return -1
}
