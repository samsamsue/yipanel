package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ypanel/internal/auth"
	"ypanel/internal/caddy"
	"ypanel/internal/monitor"
	"ypanel/internal/sysinfo"
)

// ==================== TOTP 2FA ====================

func (s *Server) is2FAEnabled() bool {
	en, _ := s.store.GetSetting("totp_enabled")
	sec, _ := s.store.GetSetting("totp_secret")
	return en == "true" && strings.TrimSpace(sec) != ""
}

func (s *Server) verify2FAOrRecovery(code string) (bool, string) {
	sec, _ := s.store.GetSetting("totp_secret")
	if auth.VerifyTOTP(sec, code, time.Now()) {
		return true, "totp"
	}
	rawHashes, _ := s.store.GetSetting("totp_recovery_hashes")
	if rawHashes != "" {
		var hashes []string
		if json.Unmarshal([]byte(rawHashes), &hashes) == nil && len(hashes) > 0 {
			if ok, rem := auth.ConsumeRecoveryCode(code, hashes); ok {
				b, _ := json.Marshal(rem)
				_ = s.store.SetSetting("totp_recovery_hashes", string(b))
				return true, "recovery"
			}
		}
	}
	return false, ""
}

func (s *Server) handle2FAStatus(w http.ResponseWriter, r *http.Request) {
	enabled := s.is2FAEnabled()
	remCount := 0
	if enabled {
		rawHashes, _ := s.store.GetSetting("totp_recovery_hashes")
		var hashes []string
		if json.Unmarshal([]byte(rawHashes), &hashes) == nil {
			remCount = len(hashes)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":            enabled,
		"recovery_remaining": remCount,
	})
}

func (s *Server) handle2FASetup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	sec, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	acct := "admin"
	if u != nil && u.Username != "" {
		acct = u.Username
	}
	uri := auth.BuildOTPAuthURI("YiPanel", acct, sec)
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":      sec,
		"otpauth_uri": uri,
	})
}

func (s *Server) handle2FAEnable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var body struct {
		Secret   string `json:"secret"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !auth.VerifyPassword(body.Password, u.PasswordHash) {
		writeErr(w, http.StatusBadRequest, "当前管理员密码不正确")
		return
	}
	if !auth.VerifyTOTP(body.Secret, body.Code, time.Now()) {
		writeErr(w, http.StatusBadRequest, "6 位动态验证码不正确，请确认手机时间已同步")
		return
	}
	plainCodes, hashes, err := auth.GenerateRecoveryCodes(8)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	hashJSON, _ := json.Marshal(hashes)
	if err := s.store.SetSetting("totp_secret", strings.TrimSpace(body.Secret)); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.SetSetting("totp_recovery_hashes", string(hashJSON))
	_ = s.store.SetSetting("totp_enabled", "true")
	s.store.AddAudit("auth.2fa.enable", u.Username, "ok", "已开启 TOTP 二次验证", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"recovery_codes": plainCodes,
	})
}

func (s *Server) handle2FADisable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var body struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !auth.VerifyPassword(body.Password, u.PasswordHash) {
		writeErr(w, http.StatusBadRequest, "当前管理员密码不正确")
		return
	}
	if s.is2FAEnabled() {
		if ok, _ := s.verify2FAOrRecovery(body.Code); !ok {
			writeErr(w, http.StatusBadRequest, "二次验证码或恢复码不正确")
			return
		}
	}
	_ = s.store.SetSetting("totp_enabled", "false")
	_ = s.store.SetSetting("totp_secret", "")
	_ = s.store.SetSetting("totp_recovery_hashes", "")
	s.store.AddAudit("auth.2fa.disable", u.Username, "ok", "已关闭 TOTP 二次验证", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ==================== Custom TLS Certificates ====================

func (s *Server) handleUploadCustomCert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		CertPEM string `json:"cert_pem"`
		KeyPEM  string `json:"key_pem"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	info, err := s.caddy.SaveNamedCustomCert(body.Name, body.CertPEM, body.KeyPEM)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("cert.upload", info.Name, "ok", fmt.Sprintf("上传自定义证书 (%s，剩余 %d 天)", info.Domain, info.DaysLeft), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"cert": info})
}

func (s *Server) handleDeleteCustomCert(w http.ResponseWriter, r *http.Request) {
	name := caddy.SanitizeCertSlug(r.PathValue("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "无效的证书名称")
		return
	}
	if sites, err := s.store.ListSites(); err == nil {
		for _, st := range sites {
			if st.Enabled && st.TLSMode == "custom" && caddy.SanitizeCertSlug(st.Config.CustomCertName) == name {
				writeErr(w, http.StatusConflict, fmt.Sprintf("证书 %s 正被站点「%s」使用，请先切换该站点证书后再删除", name, st.Name))
				return
			}
		}
	}
	if err := s.caddy.DeleteNamedCustomCert(name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("cert.delete", name, "ok", "删除自定义证书", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ==================== Resource & Container Watchdog ====================

func (s *Server) handleMonitorStatus(w http.ResponseWriter, r *http.Request) {
	if s.monitor == nil {
		writeJSON(w, http.StatusOK, monitor.Status{})
		return
	}
	writeJSON(w, http.StatusOK, s.monitor.Status())
}

func (s *Server) handleUpdateMonitorConfig(w http.ResponseWriter, r *http.Request) {
	if s.monitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "监控守护未初始化")
		return
	}
	var body monitor.Config
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.monitor.SaveConfig(body); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.AddAudit("monitor.config", "watchdog", "ok",
		fmt.Sprintf("更新告警阈值：磁盘>=%d%%，内存>=%d%%，证书<=%d天", body.DiskThreshold, body.MemThreshold, body.CertWarnDays),
		auth.ClientIP(r))
	writeJSON(w, http.StatusOK, s.monitor.Status())
}

func (s *Server) handleRunMonitorCheck(w http.ResponseWriter, r *http.Request) {
	if s.monitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "监控守护未初始化")
		return
	}
	s.monitor.CheckOnce(r.Context())
	writeJSON(w, http.StatusOK, s.monitor.Status())
}

// ==================== Container Streaming Terminal (SSE) ====================

func (s *Server) handleContainerExecStream(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Cmd        string `json:"cmd"`
		Cwd        string `json:"cwd"`
		Shell      string `json:"shell"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(body.Cmd) == "" {
		writeErr(w, http.StatusBadRequest, "命令不能为空")
		return
	}
	timeout := body.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 300 {
		timeout = 300
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendEvent := func(ev string, payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, b)
		flusher.Flush()
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
	defer cancel()

	res, err := s.docker.ExecStream(ctx, id, body.Cmd, body.Cwd, body.Shell, func(line string) {
		sendEvent("line", map[string]string{"text": line})
	})

	auditCmd := body.Cmd
	if len(auditCmd) > 120 {
		auditCmd = auditCmd[:120] + "..."
	}
	if err != nil {
		s.store.AddAudit("container.exec", id, "fail", auditCmd+" -> "+err.Error(), auth.ClientIP(r))
		sendEvent("error", map[string]any{"error": err.Error(), "exit_code": res.ExitCode, "cwd": res.Cwd})
		return
	}
	s.store.AddAudit("container.exec", id, "ok", fmt.Sprintf("[%d] %s", res.ExitCode, auditCmd), auth.ClientIP(r))
	sendEvent("done", res)
}

// ==================== Host Firewall & Listening Ports ====================

func (s *Server) panelListenPort() int {
	if _, p, err := net.SplitHostPort(strings.TrimSpace(s.cfg.ListenAddr)); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			return n
		}
	}
	return 8090
}

func (s *Server) buildPortLabels() map[int]string {
	labels := map[int]string{
		22:                  "SSH 远程登录",
		s.panelListenPort(): "YiPanel 面板",
	}
	if p, err := strconv.Atoi(s.cfg.CaddyHTTPPort); err == nil && p > 0 {
		labels[p] = "Caddy HTTP"
	}
	if p, err := strconv.Atoi(s.cfg.CaddyHTTPSPort); err == nil && p > 0 {
		labels[p] = "Caddy HTTPS"
	}
	if sites, err := s.store.ListSites(); err == nil {
		for _, st := range sites {
			if !st.Enabled {
				continue
			}
			for _, dom := range st.Domains {
				if idx := strings.LastIndex(dom, ":"); idx >= 0 {
					if p, err := strconv.Atoi(dom[idx+1:]); err == nil && p > 0 && p != 80 && p != 443 {
						labels[p] = "站点反代: " + st.Name
					}
				}
			}
		}
	}
	return labels
}

func (s *Server) handleInspectFirewall(w http.ResponseWriter, r *http.Request) {
	st := sysinfo.InspectFirewall(r.Context(), s.buildPortLabels())
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAddFirewallRule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Port    string `json:"port"`
		Proto   string `json:"proto"`
		Action  string `json:"action"`
		Comment string `json:"comment"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	protected := []int{22, s.panelListenPort()}
	if err := sysinfo.AddFirewallRule(r.Context(), body.Port, body.Proto, body.Action, body.Comment, protected); err != nil {
		s.store.AddAudit("firewall.add", body.Port, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("firewall.add", body.Port+"/"+body.Proto, "ok", fmt.Sprintf("%s %s (%s)", body.Action, body.Port, body.Comment), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, sysinfo.InspectFirewall(r.Context(), s.buildPortLabels()))
}

func (s *Server) handleToggleFirewall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	protected := []int{22, s.panelListenPort()}
	if err := sysinfo.SetFirewallEnabled(r.Context(), body.Enabled, protected); err != nil {
		s.store.AddAudit("firewall.toggle", "host", "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actText := "停用防火墙"
	if body.Enabled {
		actText = "启用防火墙（已自动放行 SSH/80/443 及 Docker 桥接网段）"
	}
	s.store.AddAudit("firewall.toggle", "host", "ok", actText, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, sysinfo.InspectFirewall(r.Context(), s.buildPortLabels()))
}

func (s *Server) handleDeleteFirewallRule(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := sysinfo.DeleteFirewallRule(r.Context(), id); err != nil {
		s.store.AddAudit("firewall.delete", id, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("firewall.delete", id, "ok", "删除防火墙规则", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, sysinfo.InspectFirewall(r.Context(), s.buildPortLabels()))
}

// ==================== Panel Config Migration Backup & Restore ====================

type panelBackupManifest struct {
	Format     string `json:"format"`
	Version    string `json:"version"`
	Hostname   string `json:"hostname"`
	ExportedAt int64  `json:"exported_at"`
	Files      int    `json:"files"`
}

func (s *Server) writePanelBackupArchive(w io.Writer) (panelBackupManifest, error) {
	tmpDir, err := os.MkdirTemp("", "ypanel-export-*")
	if err != nil {
		return panelBackupManifest{}, err
	}
	defer os.RemoveAll(tmpDir)

	snapDB := filepath.Join(tmpDir, "ypanel.db")
	if err := s.store.BackupTo(snapDB); err != nil {
		return panelBackupManifest{}, fmt.Errorf("数据库热备份失败：%w", err)
	}

	gz := gzip.NewWriter(w)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	fileCount := 0
	addFile := func(arcName, srcPath string, mode int64) error {
		st, err := os.Stat(srcPath)
		if err != nil || st.IsDir() {
			return nil
		}
		f, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		defer f.Close()
		hdr := &tar.Header{
			Name:    filepath.ToSlash(arcName),
			Size:    st.Size(),
			Mode:    mode,
			ModTime: st.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := io.Copy(tw, f); err != nil {
			return err
		}
		fileCount++
		return nil
	}

	if err := addFile("data/ypanel.db", snapDB, 0o600); err != nil {
		return panelBackupManifest{}, err
	}
	_ = addFile("data/.secret.key", s.store.SecretKeyPath(), 0o600)
	_ = addFile("caddy/Caddyfile", s.cfg.CaddyfilePath(), 0o644)

	for _, pair := range []struct {
		dir    string
		prefix string
	}{
		{s.cfg.CaddySitesDir(), "caddy/sites"},
		{s.cfg.CaddyCertsDir(), "caddy/certs"},
	} {
		_ = filepath.Walk(pair.dir, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil || info.IsDir() || info.Size() > 5<<20 {
				return nil
			}
			rel, rErr := filepath.Rel(pair.dir, p)
			if rErr != nil {
				return nil
			}
			mode := int64(0o644)
			if strings.Contains(strings.ToLower(info.Name()), "key") {
				mode = 0o600
			}
			return addFile(filepath.Join(pair.prefix, rel), p, mode)
		})
	}

	_ = filepath.Walk(s.cfg.StacksDir(), func(p string, info os.FileInfo, wErr error) error {
		if wErr != nil {
			return nil
		}
		if info.IsDir() {
			base := strings.ToLower(info.Name())
			if base == "node_modules" || base == ".git" || base == "data" || base == "logs" {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Size() > 2<<20 {
			return nil
		}
		rel, rErr := filepath.Rel(s.cfg.StacksDir(), p)
		if rErr != nil {
			return nil
		}
		mode := int64(0o644)
		if info.Name() == ".env" {
			mode = 0o600
		}
		return addFile(filepath.Join("stacks", rel), p, mode)
	})

	host, _ := os.Hostname()
	manifest := panelBackupManifest{
		Format:     "ypanel-config-backup-v1",
		Version:    "1.0.0",
		Hostname:   host,
		ExportedAt: time.Now().Unix(),
		Files:      fileCount,
	}
	mb, _ := json.MarshalIndent(manifest, "", "  ")
	_ = tw.WriteHeader(&tar.Header{
		Name:    "manifest.json",
		Size:    int64(len(mb)),
		Mode:    0o644,
		ModTime: time.Now(),
	})
	_, _ = tw.Write(mb)
	return manifest, nil
}

func (s *Server) handleExportPanelBackup(w http.ResponseWriter, r *http.Request) {
	filename := fmt.Sprintf("ypanel-config-%s.tar.gz", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	manifest, err := s.writePanelBackupArchive(w)
	if err != nil {
		s.store.AddAudit("system.backup.export", filename, "fail", err.Error(), auth.ClientIP(r))
		return
	}
	s.store.AddAudit("system.backup.export", filename, "ok", fmt.Sprintf("导出面板配置快照（%d 个文件）", manifest.Files), auth.ClientIP(r))
}

func (s *Server) handleRestorePanelBackup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败："+err.Error())
		return
	}
	password := r.FormValue("password")
	if !auth.VerifyPassword(password, u.PasswordHash) {
		writeErr(w, http.StatusBadRequest, "管理员密码不正确，已拒绝恢复")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择要恢复的面板配置归档 (.tar.gz)")
		return
	}
	defer file.Close()

	stageDir, err := os.MkdirTemp("", "ypanel-restore-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(stageDir)

	gz, err := gzip.NewReader(io.LimitReader(file, 64<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的 .tar.gz 压缩包")
		return
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	restoredFiles := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "归档读取失败："+err.Error())
			return
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(hdr.Name))
		if strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") {
			continue
		}
		allowed := clean == "manifest.json" || clean == "data/ypanel.db" || clean == "data/.secret.key" ||
			clean == "caddy/Caddyfile" || strings.HasPrefix(clean, "caddy/sites/") ||
			strings.HasPrefix(clean, "caddy/certs/") || strings.HasPrefix(clean, "stacks/")
		if !allowed {
			continue
		}
		dst := filepath.Join(stageDir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode&0o777))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, cpErr := io.Copy(out, io.LimitReader(tr, 32<<20))
		_ = out.Close()
		if cpErr != nil {
			writeErr(w, http.StatusInternalServerError, cpErr.Error())
			return
		}
		restoredFiles++
	}

	stagedDB := filepath.Join(stageDir, "data", "ypanel.db")
	if _, err := os.Stat(stagedDB); err != nil {
		writeErr(w, http.StatusBadRequest, "归档中缺少 data/ypanel.db，不是有效的 YiPanel 面板备份")
		return
	}

	safetyDir := filepath.Join(s.cfg.DataDir, "backups")
	_ = os.MkdirAll(safetyDir, 0o755)
	safetyPath := filepath.Join(safetyDir, fmt.Sprintf("pre-restore-%s.tar.gz", time.Now().Format("20060102-150405")))
	if sf, sErr := os.Create(safetyPath); sErr == nil {
		_, _ = s.writePanelBackupArchive(sf)
		_ = sf.Close()
	}

	stagedKey := filepath.Join(stageDir, "data", ".secret.key")
	if _, err := os.Stat(stagedKey); err != nil {
		stagedKey = ""
	}
	if err := s.store.RestoreFrom(stagedDB, stagedKey); err != nil {
		writeErr(w, http.StatusBadRequest, "数据库恢复失败："+err.Error())
		return
	}

	copyTree := func(srcRoot, dstRoot string) {
		_ = filepath.Walk(srcRoot, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil || info.IsDir() {
				return nil
			}
			rel, rErr := filepath.Rel(srcRoot, p)
			if rErr != nil {
				return nil
			}
			dst := filepath.Join(dstRoot, rel)
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			if b, rErr := os.ReadFile(p); rErr == nil {
				_ = os.WriteFile(dst, b, info.Mode())
			}
			return nil
		})
	}
	copyTree(filepath.Join(stageDir, "caddy", "certs"), s.cfg.CaddyCertsDir())
	copyTree(filepath.Join(stageDir, "stacks"), s.cfg.StacksDir())

	if pd, err := s.store.GetSetting("panel_domain"); err == nil {
		s.caddy.SetPanelDomain(pd, s.cfg.ListenAddr)
	}
	if sites, err := s.store.ListSites(); err == nil {
		_, _ = s.caddy.SyncAll(sites, s.acmeEmail())
	}

	s.store.AddAudit("system.backup.restore", "panel", "ok",
		fmt.Sprintf("已恢复面板配置快照（%d 个文件，恢复前快照已保存至 %s）", restoredFiles, filepath.Base(safetyPath)),
		auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"restored_files": restoredFiles,
		"safety_backup":  filepath.Base(safetyPath),
	})
}
