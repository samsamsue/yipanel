package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"ypanel/internal/auth"
	"ypanel/internal/dbops"
	"ypanel/internal/store"
)

type enrichedSnapshotChain struct {
	dbops.SnapshotChain
	JobName         string `json:"job_name,omitempty"`
	JobSchedule     string `json:"job_schedule,omitempty"`
	JobMode         string `json:"job_mode,omitempty"`
	JobKeepLocal    bool   `json:"job_keep_local"`
	StorageName     string `json:"storage_name,omitempty"`
	StorageProvider string `json:"storage_provider,omitempty"`
}

func (s *Server) handleListBackupChains(w http.ResponseWriter, r *http.Request) {
	chains := s.dbops.ListSnapshotChains()
	jobs, _ := s.store.ListCronJobs()
	storages, _ := s.store.ListStorageTargets()

	jobByID := map[int64]*store.CronJob{}
	for _, j := range jobs {
		jobByID[j.ID] = j
	}
	stByID := map[int64]*store.StorageTarget{}
	maskedStorages := make([]*store.StorageTarget, 0, len(storages))
	for _, st := range storages {
		stByID[st.ID] = st
		maskedStorages = append(maskedStorages, st.Masked())
	}

	seenJobIDs := map[int64]bool{}
	out := make([]enrichedSnapshotChain, 0, len(chains))
	for _, ch := range chains {
		ec := enrichedSnapshotChain{
			SnapshotChain: ch,
			JobKeepLocal:  true,
		}
		if j, ok := jobByID[ch.JobID]; ok {
			seenJobIDs[j.ID] = true
			ec.JobName = j.Name
			ec.JobSchedule = j.Schedule
			ec.JobMode = j.BackupMode
			ec.JobKeepLocal = j.KeepLocal
			if ec.StorageID == 0 && j.StorageID > 0 {
				ec.StorageID = j.StorageID
			}
			if ec.ExcludePatterns == "" && j.ExcludePatterns != "" {
				ec.ExcludePatterns = j.ExcludePatterns
			}
		}
		if st, ok := stByID[ec.StorageID]; ok {
			ec.StorageName = st.Name
			ec.StorageProvider = st.Provider
		}
		out = append(out, ec)
	}

	// Surface configured dir_backup/site_backup jobs that haven't produced their first baseline snapshot yet
	pendingJobs := make([]*store.CronJob, 0)
	for _, j := range jobs {
		if (j.JobType == "dir_backup" || j.JobType == "site_backup") && !seenJobIDs[j.ID] {
			pendingJobs = append(pendingJobs, j)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"chains":       out,
		"pending_jobs": pendingJobs,
		"storages":     maskedStorages,
	})
}

func (s *Server) handleInspectBackupArchive(w http.ResponseWriter, r *http.Request) {
	relFile := strings.TrimSpace(r.URL.Query().Get("file"))
	if relFile == "" {
		writeErr(w, http.StatusBadRequest, "缺少 file 参数")
		return
	}
	storageID, _ := parseID(r.URL.Query().Get("storage_id"))

	// Prefer local file when available
	if abs, err := s.dbops.ResolveBackupPath(relFile); err == nil {
		if _, stErr := os.Stat(abs); stErr == nil {
			insp, iErr := s.dbops.InspectLocalArchive(relFile)
			if iErr != nil {
				writeErr(w, http.StatusBadRequest, iErr.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"inspection": insp, "source": "local"})
			return
		}
	}

	// Fallback to remote storage streaming inspection when local copy was removed
	if storageID > 0 {
		tgt, drv, err := s.openStorageDriver(storageID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "本地归档不存在且远程存储不可用: "+err.Error())
			return
		}
		rc, sz, err := drv.Download(r.Context(), relFile)
		if err != nil {
			s.notifyStorageError(tgt.Name, "读取远程增量归档明细失败: "+relFile, err)
			writeErr(w, http.StatusBadRequest, "从远程存储读取失败: "+err.Error())
			return
		}
		defer rc.Close()
		insp, iErr := s.dbops.InspectArchiveStreamRich(path.Base(relFile), sz, rc)
		if iErr != nil {
			writeErr(w, http.StatusBadRequest, iErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"inspection": insp, "source": "remote"})
		return
	}

	writeErr(w, http.StatusNotFound, "本地归档文件不存在（如仅保存于远程存储，请确保已关联存储源）")
}

func (s *Server) handleRunChainSnapshot(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	chain, err := s.dbops.GetSnapshotChain(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	var body struct {
		ForceFull bool `json:"force_full"`
	}
	_ = decodeJSON(r, &body)

	if body.ForceFull {
		if err := s.dbops.ResetSnapshotChain(id); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// If bound to a CronJob, execute via Scheduler so remote sync + webhook alerts run uniformly
	if chain.JobID > 0 {
		if job, jErr := s.store.GetCronJob(chain.JobID); jErr == nil {
			out, runErr := s.cron.RunJob(r.Context(), job)
			status := "ok"
			errMsg := ""
			if runErr != nil {
				status = "fail"
				errMsg = runErr.Error()
			}
			action := "backup.chain.snapshot"
			if body.ForceFull {
				action = "backup.chain.baseline"
			}
			s.store.AddAudit(action, chain.TargetPath, status, errMsg, auth.ClientIP(r))
			if runErr != nil {
				writeErr(w, http.StatusBadRequest, runErr.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
			return
		}
	}

	// Standalone chain (manifest without active cron job)
	mode := dbops.BackupModeIncremental
	if body.ForceFull {
		mode = dbops.BackupModeFull
	}
	keep := chain.KeepCount
	if keep <= 0 {
		keep = 7
	}
	res, runErr := s.dbops.BackupDirectoryWithOptions(r.Context(), chain.JobID, chain.TargetPath, mode, chain.ExcludePatterns, keep)
	if runErr != nil {
		s.store.AddAudit("backup.chain.snapshot", chain.TargetPath, "fail", runErr.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, runErr.Error())
		return
	}
	out := "已生成快照"
	if res.Skipped {
		out = fmt.Sprintf("目录无文件变更（监控 %d 个文件），已跳过本次增量快照", res.TotalFiles)
	} else if res.Backup != nil {
		out = fmt.Sprintf("快照生成成功: %s (%d bytes)", res.Backup.Name, res.Backup.Size)
	}
	s.store.AddAudit("backup.chain.snapshot", chain.TargetPath, "ok", out, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out, "skipped": res.Skipped})
}

func (s *Server) handleRestoreBackupChain(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	chain, err := s.dbops.GetSnapshotChain(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	var body struct {
		Archive      string `json:"archive"`
		DestDir      string `json:"dest_dir"`
		ApplyDeletes *bool  `json:"apply_deletes"`
		CleanExtra   *bool  `json:"clean_extra"`
		StorageID    int64  `json:"storage_id"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Archive) == "" {
		writeErr(w, http.StatusBadRequest, "请指定要恢复的快照节点")
		return
	}
	applyDeletes := true
	if body.ApplyDeletes != nil {
		applyDeletes = *body.ApplyDeletes
	}
	cleanExtra := applyDeletes
	if body.CleanExtra != nil {
		cleanExtra = *body.CleanExtra
	}

	storageID := body.StorageID
	if storageID <= 0 {
		storageID = chain.StorageID
	}
	if storageID <= 0 && chain.JobID > 0 {
		if job, err := s.store.GetCronJob(chain.JobID); err == nil {
			storageID = job.StorageID
		}
	}

	var fetcher func(ctx context.Context, relKey string) (io.ReadCloser, error)
	if storageID > 0 {
		tgt, drv, oErr := s.openStorageDriver(storageID)
		if oErr == nil && drv != nil {
			fetcher = func(ctx context.Context, relKey string) (io.ReadCloser, error) {
				rc, _, dErr := drv.Download(ctx, relKey)
				if dErr != nil {
					s.notifyStorageError(tgt.Name, "链式恢复拉取远程归档失败: "+relKey, dErr)
					return nil, dErr
				}
				return rc, nil
			}
		}
	}

	report, err := s.dbops.RestoreSnapshotWithOpts(r.Context(), id, body.Archive, body.DestDir, applyDeletes, cleanExtra, fetcher)
	if err != nil {
		s.store.AddAudit("backup.chain.restore", chain.TargetPath, "fail", err.Error(), auth.ClientIP(r))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := fmt.Sprintf("回放 %d 个归档 -> %s（写入 %d，删除 %d）", len(report.ArchivesUsed), report.DestDir, report.FilesWritten, report.FilesDeleted)
	s.store.AddAudit("backup.chain.restore", chain.TargetPath, "ok", detail, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": report})
}

func (s *Server) handleResetBackupChain(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.dbops.ResetSnapshotChain(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("backup.chain.reset", id, "ok", "重置增量追踪清单（下次备份将重建全量基线）", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteBackupChain(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	purge := r.URL.Query().Get("purge") == "1" || r.URL.Query().Get("purge") == "true"
	if err := s.dbops.DeleteSnapshotChain(id, purge); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := "移除增量追踪记录"
	if purge {
		detail = "移除追踪记录并清理本地归档文件"
	}
	s.store.AddAudit("backup.chain.delete", id, "ok", detail, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePreviewDirBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target          string `json:"target"`
		ExcludePatterns string `json:"exclude_patterns"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	rep, err := s.dbops.PreviewDirectoryBackup(r.Context(), body.Target, body.ExcludePatterns)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": rep})
}

func (s *Server) handleDryRunBackupChain(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	rep, err := s.dbops.PreviewChainPendingChanges(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": rep})
}

func (s *Server) handleExtractArchiveFile(w http.ResponseWriter, r *http.Request) {
	relFile := strings.TrimSpace(r.URL.Query().Get("file"))
	targetPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relFile == "" || targetPath == "" {
		writeErr(w, http.StatusBadRequest, "缺少 file 或 path 参数")
		return
	}
	storageID, _ := parseID(r.URL.Query().Get("storage_id"))

	var rc io.ReadCloser
	if abs, err := s.dbops.ResolveBackupPath(relFile); err == nil {
		if f, oErr := os.Open(abs); oErr == nil {
			rc = f
		}
	}
	if rc == nil && storageID > 0 {
		tgt, drv, err := s.openStorageDriver(storageID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "本地归档不存在且远程存储不可用: "+err.Error())
			return
		}
		dl, _, err := drv.Download(r.Context(), relFile)
		if err != nil {
			s.notifyStorageError(tgt.Name, "单文件提取拉取远程归档失败: "+relFile, err)
			writeErr(w, http.StatusBadRequest, "从远程存储拉取失败: "+err.Error())
			return
		}
		rc = dl
	}
	if rc == nil {
		writeErr(w, http.StatusNotFound, "归档文件不存在")
		return
	}
	defer rc.Close()

	// Buffer up to 32MB check? Stream directly after verifying found by buffering into temp or memory if small;
	// to return clean HTTP 404 when path not found, extract into a temp file first then serve!
	tmpF, err := os.CreateTemp("", "ypanel-extract-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath := tmpF.Name()
	defer func() {
		_ = tmpF.Close()
		_ = os.Remove(tmpPath)
	}()

	if _, err := s.dbops.ExtractSingleFileFromArchive(rc, targetPath, tmpF); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	_, _ = tmpF.Seek(0, io.SeekStart)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", path.Base(targetPath)))
	_, _ = io.Copy(w, tmpF)
}
