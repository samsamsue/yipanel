package api

import (
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"

	"ypanel/internal/auth"
	"ypanel/internal/notify"
	"ypanel/internal/storage"
	"ypanel/internal/store"
)

// --- Remote Storage Targets ---

func (s *Server) handleListStorageTargets(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListStorageTargets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	masked := make([]*store.StorageTarget, 0, len(items))
	for _, it := range items {
		masked = append(masked, it.Masked())
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": masked})
}

func (s *Server) handleGetStorageTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	tgt, err := s.store.GetStorageTarget(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "远程存储不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"target": tgt.Masked()})
}

func (s *Server) handleCreateStorageTarget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string         `json:"name"`
		Provider  string         `json:"provider"`
		IsDefault bool           `json:"is_default"`
		Config    storage.Config `json:"config"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "存储名称不能为空")
		return
	}
	if _, err := storage.NewDriver(req.Provider, req.Config); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.store.CreateStorageTarget(&store.StorageTarget{
		Name:      req.Name,
		Provider:  req.Provider,
		IsDefault: req.IsDefault,
		Config:    req.Config,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("storage.create", created.Name, "ok", created.Provider, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"target": created.Masked()})
}

func (s *Server) handleUpdateStorageTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	existing, err := s.store.GetStorageTarget(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "远程存储不存在")
		return
	}
	var req struct {
		Name      string         `json:"name"`
		Provider  string         `json:"provider"`
		IsDefault bool           `json:"is_default"`
		Config    storage.Config `json:"config"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "存储名称不能为空")
		return
	}
	req.Config.MergeSecrets(existing.Config)
	if _, err := storage.NewDriver(req.Provider, req.Config); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	existing.Name = req.Name
	existing.Provider = req.Provider
	existing.IsDefault = req.IsDefault
	existing.Config = req.Config
	if err := s.store.UpdateStorageTarget(existing); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("storage.update", existing.Name, "ok", existing.Provider, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"target": existing.Masked()})
}

func (s *Server) handleDeleteStorageTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	if err := s.store.DeleteStorageTarget(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("storage.delete", fmt.Sprintf("#%d", id), "ok", "删除远程存储", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSetDefaultStorageTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	if id > 0 {
		if _, err := s.store.GetStorageTarget(id); err != nil {
			writeErr(w, http.StatusNotFound, "远程存储不存在")
			return
		}
	}
	if err := s.store.SetDefaultStorageTarget(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("storage.default", fmt.Sprintf("#%d", id), "ok", "更新默认备份存储", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestStorageTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	tgt, err := s.store.GetStorageTarget(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "远程存储不存在")
		return
	}
	drv, err := storage.NewDriver(tgt.Provider, tgt.Config)
	if err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.notifyStorageError(tgt.Name, "初始化连接测试", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := drv.Test(r.Context()); err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.store.AddAudit("storage.test", tgt.Name, "fail", err.Error(), auth.ClientIP(r))
		s.notifyStorageError(tgt.Name, "连接测试失败", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")
	s.store.AddAudit("storage.test", tgt.Name, "ok", "连接测试通过", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "连接测试成功"})
}

func (s *Server) handleTestStorageConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64          `json:"id"`
		Provider string         `json:"provider"`
		Config   storage.Config `json:"config"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.ID > 0 {
		if existing, err := s.store.GetStorageTarget(req.ID); err == nil {
			req.Config.MergeSecrets(existing.Config)
		}
	}
	drv, err := storage.NewDriver(req.Provider, req.Config)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := drv.Test(r.Context()); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "连接测试成功"})
}

// --- Remote Object Browser & Restore ---

func (s *Server) openStorageDriver(id int64) (*store.StorageTarget, storage.Driver, error) {
	tgt, err := s.store.GetStorageTarget(id)
	if err != nil {
		return nil, nil, err
	}
	drv, err := storage.NewDriver(tgt.Provider, tgt.Config)
	if err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		return tgt, nil, err
	}
	return tgt, drv, nil
}

func (s *Server) handleListStorageObjects(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	tgt, drv, err := s.openStorageDriver(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	prefix := strings.TrimSpace(r.URL.Query().Get("prefix"))
	items, err := drv.List(r.Context(), prefix)
	if err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.notifyStorageError(tgt.Name, "列出远程文件失败", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"target":  tgt.Masked(),
		"prefix":  prefix,
		"objects": items,
	})
}

func (s *Server) handleDownloadStorageObject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少文件 key 参数")
		return
	}
	tgt, drv, err := s.openStorageDriver(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	rc, size, err := drv.Download(r.Context(), key)
	if err != nil {
		s.notifyStorageError(tgt.Name, "下载远程文件失败: "+key, err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", path.Base(key)))
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleUploadStorageObject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	tgt, drv, err := s.openStorageDriver(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择要上传的文件")
		return
	}
	defer f.Close()
	prefix := strings.TrimSpace(r.FormValue("prefix"))
	relKey := hdr.Filename
	if prefix != "" {
		relKey = strings.Trim(prefix, "/") + "/" + hdr.Filename
	}
	if err := drv.Upload(r.Context(), relKey, f, hdr.Size); err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.notifyStorageError(tgt.Name, "上传远程文件失败: "+relKey, err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")
	s.store.AddAudit("storage.upload", tgt.Name, "ok", relKey, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": relKey})
}

func (s *Server) handleDeleteStorageObject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少文件 key 参数")
		return
	}
	tgt, drv, err := s.openStorageDriver(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err := drv.Delete(r.Context(), key); err != nil {
		s.notifyStorageError(tgt.Name, "删除远程文件失败: "+key, err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("storage.object.delete", tgt.Name, "ok", key, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRestoreFromStorageObject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效存储 ID")
		return
	}
	var body struct {
		Key    string `json:"key"`
		Stack  string `json:"stack"`
		DBType string `json:"db_type"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Key) == "" || strings.TrimSpace(body.Stack) == "" || strings.TrimSpace(body.DBType) == "" {
		writeErr(w, http.StatusBadRequest, "请指定远程文件 key、目标环境栈与数据库类型")
		return
	}
	tgt, drv, err := s.openStorageDriver(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	rc, _, err := drv.Download(r.Context(), body.Key)
	if err != nil {
		s.notifyStorageError(tgt.Name, "拉取远程备份进行恢复失败: "+body.Key, err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	defer rc.Close()

	if err := s.dbops.RestoreStream(r.Context(), body.Stack, body.DBType, path.Base(body.Key), rc); err != nil {
		s.store.AddAudit("db.restore.remote", body.Stack+":"+body.DBType, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.restore.remote", body.Stack+":"+body.DBType, "ok", tgt.Name+"/"+body.Key, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) notifyStorageError(storageName, action string, err error) {
	if s.notifier == nil || err == nil {
		return
	}
	s.notifier.Emit(notify.Event{
		Type:    notify.EventStorageError,
		Level:   notify.LevelError,
		Title:   fmt.Sprintf("远程存储异常：%s", storageName),
		Target:  storageName,
		Message: fmt.Sprintf("%s：%s", action, err.Error()),
	})
}

// --- Webhooks & Delivery Logs ---

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	hooks, err := s.store.ListWebhooks()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	masked := make([]*store.Webhook, 0, len(hooks))
	for _, h := range hooks {
		masked = append(masked, h.Masked())
	}
	deliveries, _ := s.store.ListWebhookDeliveries(30)
	writeJSON(w, http.StatusOK, map[string]any{
		"webhooks":   masked,
		"deliveries": deliveries,
	})
}

func (s *Server) handleGetWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效 Webhook ID")
		return
	}
	wh, err := s.store.GetWebhook(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Webhook 不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhook": wh.Masked()})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	var req store.Webhook
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	req.URL = strings.TrimSpace(req.URL)
	if req.Provider == "" {
		req.Provider = "generic"
	}
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "通知通道名称不能为空")
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, "Webhook URL（或 Telegram Bot Token）不能为空")
		return
	}
	if req.Provider == "telegram" && strings.TrimSpace(req.ChatID) == "" {
		writeErr(w, http.StatusBadRequest, "Telegram 通道必须填写 Chat ID")
		return
	}
	if len(req.Events) == 0 {
		req.Events = []string{notify.EventBackupFailed, notify.EventStorageError, notify.EventCronFailed}
	}
	created, err := s.store.CreateWebhook(&req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("webhook.create", created.Name, "ok", created.Provider, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"webhook": created.Masked()})
}

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效 Webhook ID")
		return
	}
	existing, err := s.store.GetWebhook(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Webhook 不存在")
		return
	}
	var req store.Webhook
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "通知通道名称不能为空")
		return
	}
	existing.Name = req.Name
	if p := strings.ToLower(strings.TrimSpace(req.Provider)); p != "" {
		existing.Provider = p
	}
	if u := strings.TrimSpace(req.URL); u != "" {
		existing.URL = u
	}
	if sec := strings.TrimSpace(req.Secret); sec != "" {
		existing.Secret = sec
	}
	existing.ChatID = strings.TrimSpace(req.ChatID)
	existing.Events = req.Events
	existing.Enabled = req.Enabled
	if err := s.store.UpdateWebhook(existing); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("webhook.update", existing.Name, "ok", existing.Provider, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"webhook": existing.Masked()})
}

func (s *Server) handleToggleWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效 Webhook ID")
		return
	}
	existing, err := s.store.GetWebhook(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Webhook 不存在")
		return
	}
	existing.Enabled = !existing.Enabled
	if err := s.store.UpdateWebhook(existing); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhook": existing.Masked()})
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效 Webhook ID")
		return
	}
	if err := s.store.DeleteWebhook(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("webhook.delete", fmt.Sprintf("#%d", id), "ok", "删除通知通道", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效 Webhook ID")
		return
	}
	wh, err := s.store.GetWebhook(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Webhook 不存在")
		return
	}
	deliv, sendErr := s.notifier.SendTest(r.Context(), wh)
	if sendErr != nil {
		s.store.AddAudit("webhook.test", wh.Name, "fail", sendErr.Error(), auth.ClientIP(r))
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":       false,
			"error":    sendErr.Error(),
			"delivery": deliv,
		})
		return
	}
	s.store.AddAudit("webhook.test", wh.Name, "ok", fmt.Sprintf("HTTP %d (%dms)", deliv.HTTPCode, deliv.DurationMs), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"delivery": deliv,
	})
}
