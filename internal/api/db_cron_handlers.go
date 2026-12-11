package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ypanel/internal/auth"
	"ypanel/internal/cronmgr"
	"ypanel/internal/notify"
	"ypanel/internal/storage"
	"ypanel/internal/store"
)

// --- Databases & Backups ---

func (s *Server) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	storages, _ := s.store.ListStorageTargets()
	maskedStorages := make([]*store.StorageTarget, 0, len(storages))
	for _, st := range storages {
		maskedStorages = append(maskedStorages, st.Masked())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"databases": s.dbops.ListInstances(r.Context()),
		"backups":   s.dbops.ListBackups(),
		"storages":  maskedStorages,
		"site_dirs":  s.dbops.ListSiteDirs(),
		"quick_dirs": s.dbops.ListBackupQuickDirs(),
	})
}

func (s *Server) handleBackupDatabase(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	var body struct {
		KeepCount int   `json:"keep_count"`
		StorageID int64 `json:"storage_id"`
		KeepLocal *bool `json:"keep_local"`
	}
	_ = decodeJSON(r, &body)
	if body.KeepCount <= 0 {
		body.KeepCount = 7
	}
	keepLocal := true
	if body.KeepLocal != nil {
		keepLocal = *body.KeepLocal
	}

	bf, err := s.dbops.Backup(r.Context(), stack, dbType, body.KeepCount)
	if err != nil {
		s.store.AddAudit("db.backup", stack+":"+dbType, "fail", err.Error(), auth.ClientIP(r))
		if s.notifier != nil {
			s.notifier.Emit(notify.Event{
				Type:    notify.EventBackupFailed,
				Level:   notify.LevelError,
				Title:   fmt.Sprintf("数据库手动备份失败：%s (%s)", stack, dbType),
				Target:  stack + ":" + dbType,
				Message: err.Error(),
			})
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	remoteNote := ""
	if body.StorageID > 0 {
		tgt, drv, openErr := s.openStorageDriver(body.StorageID)
		if openErr != nil {
			errMsg := fmt.Sprintf("本地备份已生成，但远程存储不可用：%v", openErr)
			s.store.AddAudit("db.backup.remote", stack+":"+dbType, "fail", errMsg, auth.ClientIP(r))
			if s.notifier != nil {
				s.notifier.Emit(notify.Event{
					Type:    notify.EventStorageError,
					Level:   notify.LevelError,
					Title:   "备份上传远程存储失败",
					Target:  stack + ":" + dbType,
					Message: errMsg,
				})
				s.notifier.Emit(notify.Event{
					Type:    notify.EventBackupFailed,
					Level:   notify.LevelError,
					Title:   fmt.Sprintf("数据库远程备份失败：%s (%s)", stack, dbType),
					Target:  stack + ":" + dbType,
					Message: errMsg,
				})
			}
			writeErr(w, http.StatusBadRequest, errMsg)
			return
		}
		localPath, rErr := s.dbops.ResolveBackupPath(bf.File)
		if rErr != nil {
			writeErr(w, http.StatusBadRequest, rErr.Error())
			return
		}
		remoteKey := "db/" + bf.File
		if uErr := storage.UploadFile(r.Context(), drv, remoteKey, localPath); uErr != nil {
			_ = s.store.UpdateStorageStatus(tgt.ID, "fail", uErr.Error())
			s.store.AddAudit("db.backup.remote", tgt.Name, "fail", uErr.Error(), auth.ClientIP(r))
			s.notifyStorageError(tgt.Name, "上传数据库备份失败 ("+remoteKey+")", uErr)
			if s.notifier != nil {
				s.notifier.Emit(notify.Event{
					Type:    notify.EventBackupFailed,
					Level:   notify.LevelError,
					Title:   fmt.Sprintf("数据库备份上传至「%s」失败", tgt.Name),
					Target:  stack + ":" + dbType,
					Message: uErr.Error(),
				})
			}
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("本地备份成功，但上传至 %s 失败: %v", tgt.Name, uErr))
			return
		}
		_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")
		_, pErr := storage.PruneRemote(r.Context(), drv, "db/"+bf.Stack, fmt.Sprintf("%s-%s-", stack, dbType), body.KeepCount)
		if pErr != nil {
			s.notifyStorageError(tgt.Name, "清理远程旧备份失败", pErr)
		}
		remoteNote = fmt.Sprintf("已同步至 %s (%s)", tgt.Name, remoteKey)
		if !keepLocal {
			_ = os.Remove(localPath)
			remoteNote += "，已清理本地副本"
		}
	}

	detail := bf.File
	if remoteNote != "" {
		detail += " · " + remoteNote
	}
	s.store.AddAudit("db.backup", stack+":"+dbType, "ok", detail, auth.ClientIP(r))
	if s.notifier != nil {
		s.notifier.Emit(notify.Event{
			Type:    notify.EventBackupSuccess,
			Level:   notify.LevelInfo,
			Title:   fmt.Sprintf("数据库备份成功：%s (%s)", stack, dbType),
			Target:  stack + ":" + dbType,
			Message: detail,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"backup":      bf,
		"remote_note": remoteNote,
	})
}

func (s *Server) handleUploadBackupToRemote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File        string `json:"file"`
		StorageID   int64  `json:"storage_id"`
		DeleteLocal bool   `json:"delete_local"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.File) == "" || body.StorageID <= 0 {
		writeErr(w, http.StatusBadRequest, "请指定本地备份文件与目标远程存储")
		return
	}
	localPath, err := s.dbops.ResolveBackupPath(body.File)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(localPath); err != nil {
		writeErr(w, http.StatusNotFound, "本地备份文件不存在")
		return
	}
	tgt, drv, err := s.openStorageDriver(body.StorageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	rel := strings.TrimLeft(filepath.ToSlash(body.File), "/")
	remoteKey := "db/" + rel
	if strings.HasPrefix(rel, "sites/") || strings.HasPrefix(rel, "dirs/") {
		remoteKey = rel
	}
	if err := storage.UploadFile(r.Context(), drv, remoteKey, localPath); err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.store.AddAudit("db.backup.upload", tgt.Name, "fail", err.Error(), auth.ClientIP(r))
		s.notifyStorageError(tgt.Name, "手动补传备份失败 ("+remoteKey+")", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")
	if body.DeleteLocal {
		_ = os.Remove(localPath)
	}
	s.store.AddAudit("db.backup.upload", tgt.Name, "ok", remoteKey, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"remote_key": remoteKey,
		"storage":    tgt.Name,
	})
}

func (s *Server) handleRestoreDatabase(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	var body struct {
		File string `json:"file"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.File) == "" {
		writeErr(w, http.StatusBadRequest, "请指定要恢复的备份文件")
		return
	}
	if err := s.dbops.RestoreFromFile(r.Context(), stack, dbType, body.File); err != nil {
		s.store.AddAudit("db.restore", stack+":"+dbType, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.restore", stack+":"+dbType, "ok", body.File, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleImportDatabase(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择 SQL 或备份文件")
		return
	}
	defer f.Close()
	if err := s.dbops.RestoreStream(r.Context(), stack, dbType, header.Filename, f); err != nil {
		s.store.AddAudit("db.import", stack+":"+dbType, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.import", stack+":"+dbType, "ok", header.Filename, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("file")
	abs, err := s.dbops.ResolveBackupPath(rel)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(abs); err != nil {
		writeErr(w, http.StatusNotFound, "备份文件不存在")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(abs)))
	http.ServeFile(w, r, abs)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("file")
	if r.URL.Query().Get("force") != "1" {
		if inChain, targetPath := s.dbops.IsArchiveInActiveChain(rel); inChain {
			writeErr(w, http.StatusConflict, fmt.Sprintf("该归档属于目录 %s 的当前活跃增量恢复链，禁止单独删除以防断链；如需重建请前往「增量备份」重置基线", targetPath))
			return
		}
	}
	if err := s.dbops.DeleteBackup(rel); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.backup.delete", rel, "ok", "删除备份", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Cron Jobs ---

func (s *Server) handleListCronJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.store.ListCronJobs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	storages, _ := s.store.ListStorageTargets()
	maskedStorages := make([]*store.StorageTarget, 0, len(storages))
	for _, st := range storages {
		maskedStorages = append(maskedStorages, st.Masked())
	}
	loc, tzName := s.cron.Location()
	nowLoc := time.Now().In(loc)
	type cronJobDTO struct {
		*store.CronJob
		NextRunAt   int64  `json:"next_run_at"`
		NextRunText string `json:"next_run_text,omitempty"`
	}
	outJobs := make([]cronJobDTO, 0, len(jobs))
	for _, j := range jobs {
		dto := cronJobDTO{CronJob: j}
		if j.Enabled {
			if nt, ok := cronmgr.NextRun(j.Schedule, nowLoc); ok {
				dto.NextRunAt = nt.Unix()
				dto.NextRunText = nt.Format("2006-01-02 15:04")
			}
		}
		outJobs = append(outJobs, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":             outJobs,
		"storages":         maskedStorages,
		"scheduler_time":   nowLoc.Format("2006-01-02 15:04:05"),
		"scheduler_tz":     tzName,
		"scheduler_offset": cronmgr.FormatOffset(nowLoc),
	})
}

func (s *Server) handleCreateCronJob(w http.ResponseWriter, r *http.Request) {
	var req store.CronJob
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Schedule = strings.TrimSpace(req.Schedule)
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "任务名称不能为空")
		return
	}
	if err := cronmgr.Validate(req.Schedule); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.JobType == "dir_backup" || req.JobType == "site_backup" {
		if _, _, err := s.dbops.ResolveBackupSourceDir(req.Target); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.BackupMode != "incremental" {
		req.BackupMode = "full"
	}
	req.ExcludePatterns = strings.TrimSpace(req.ExcludePatterns)
	if req.StorageID > 0 {
		if _, err := s.store.GetStorageTarget(req.StorageID); err != nil {
			writeErr(w, http.StatusBadRequest, "指定的远程存储不存在")
			return
		}
	}
	created, err := s.store.CreateCronJob(&req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("cron.create", created.Name, "ok", created.Schedule+" · "+created.JobType, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"job": created})
}

func (s *Server) handleUpdateCronJob(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效任务 ID")
		return
	}
	existing, err := s.store.GetCronJob(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "计划任务不存在")
		return
	}
	var req store.CronJob
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := cronmgr.Validate(req.Schedule); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.StorageID > 0 {
		if _, err := s.store.GetStorageTarget(req.StorageID); err != nil {
			writeErr(w, http.StatusBadRequest, "指定的远程存储不存在")
			return
		}
	}
	if req.JobType == "dir_backup" || req.JobType == "site_backup" {
		if _, _, err := s.dbops.ResolveBackupSourceDir(req.Target); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	existing.Name = strings.TrimSpace(req.Name)
	existing.Schedule = strings.TrimSpace(req.Schedule)
	existing.JobType = strings.TrimSpace(req.JobType)
	existing.Target = strings.TrimSpace(req.Target)
	if req.BackupMode == "incremental" {
		existing.BackupMode = "incremental"
	} else {
		existing.BackupMode = "full"
	}
	existing.ExcludePatterns = strings.TrimSpace(req.ExcludePatterns)
	if req.KeepCount > 0 {
		existing.KeepCount = req.KeepCount
	}
	existing.StorageID = req.StorageID
	existing.KeepLocal = req.KeepLocal
	existing.Enabled = req.Enabled
	if err := s.store.UpdateCronJob(existing); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("cron.update", existing.Name, "ok", existing.Schedule, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"job": existing})
}

func (s *Server) handleDeleteCronJob(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效任务 ID")
		return
	}
	if err := s.store.DeleteCronJob(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("cron.delete", fmt.Sprintf("#%d", id), "ok", "删除计划任务", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRunCronJob(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效任务 ID")
		return
	}
	job, err := s.store.GetCronJob(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "计划任务不存在")
		return
	}
	out, runErr := s.cron.RunJob(r.Context(), job)
	status := "ok"
	errMsg := ""
	if runErr != nil {
		status = "fail"
		errMsg = runErr.Error()
	}
	s.store.AddAudit("cron.run", job.Name, status, errMsg, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     runErr == nil,
		"output": out,
		"error":  errMsg,
	})
}

// --- Multi-Database & User Management (MySQL / PostgreSQL) ---

func (s *Server) handleManageDatabase(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	inst, schemas, users, err := s.dbops.ListSchemasAndUsers(r.Context(), stack, dbType)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instance":  inst,
		"databases": schemas,
		"users":     users,
	})
}

func (s *Server) handleCreateSchema(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	var body struct {
		DBName   string `json:"db_name"`
		Username string `json:"username"`
		Password string `json:"password"`
		Charset  string `json:"charset"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	dsn, err := s.dbops.CreateDatabaseAndUser(r.Context(), stack, dbType, body.DBName, body.Username, body.Password, body.Charset)
	if err != nil {
		s.store.AddAudit("db.schema.create", stack+":"+body.DBName, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.schema.create", stack+":"+body.DBName, "ok", "新建数据库及授权账号", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dsn": dsn})
}

func (s *Server) handleDropSchema(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	dbName := r.PathValue("db")
	if err := s.dbops.DropDatabase(r.Context(), stack, dbType, dbName); err != nil {
		s.store.AddAudit("db.schema.drop", stack+":"+dbName, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.schema.drop", stack+":"+dbName, "ok", "删除数据库", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleBackupNamedSchema(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	dbName := r.PathValue("db")
	var body struct {
		KeepCount int `json:"keep_count"`
	}
	_ = decodeJSON(r, &body)
	if body.KeepCount <= 0 {
		body.KeepCount = 7
	}
	bf, err := s.dbops.BackupNamedDatabase(r.Context(), stack, dbType, dbName, body.KeepCount)
	if err != nil {
		s.store.AddAudit("db.backup", stack+":"+dbName, "fail", err.Error(), auth.ClientIP(r))
		if s.notifier != nil {
			s.notifier.Emit(notify.Event{
				Type:    notify.EventBackupFailed,
				Level:   notify.LevelError,
				Title:   fmt.Sprintf("单库备份失败：%s / %s", stack, dbName),
				Target:  stack + ":" + dbName,
				Message: err.Error(),
			})
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.backup", stack+":"+dbName, "ok", bf.File, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "backup": bf})
}

func (s *Server) handleChangeDBUserPassword(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	var body struct {
		Username string `json:"username"`
		Host     string `json:"host"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.dbops.ChangeUserPassword(r.Context(), stack, dbType, body.Username, body.Host, body.Password); err != nil {
		s.store.AddAudit("db.user.password", stack+":"+body.Username, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.user.password", stack+":"+body.Username, "ok", "修改数据库用户密码", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDropDBUser(w http.ResponseWriter, r *http.Request) {
	stack := r.PathValue("stack")
	dbType := r.PathValue("type")
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	host := strings.TrimSpace(r.URL.Query().Get("host"))
	if err := s.dbops.DropUser(r.Context(), stack, dbType, username, host); err != nil {
		s.store.AddAudit("db.user.drop", stack+":"+username, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("db.user.drop", stack+":"+username, "ok", "删除数据库用户", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
