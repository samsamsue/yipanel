package cronmgr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"ypanel/internal/dbops"
	"ypanel/internal/notify"
	"ypanel/internal/storage"
	"ypanel/internal/store"
)

type Scheduler struct {
	store    *store.Store
	dbops    *dbops.Manager
	notifier *notify.Dispatcher
	stopCh   chan struct{}
	once     sync.Once
}

func NewScheduler(st *store.Store, db *dbops.Manager, notifier *notify.Dispatcher) *Scheduler {
	return &Scheduler{
		store:    st,
		dbops:    db,
		notifier: notifier,
		stopCh:   make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		var lastMinute int64
		for {
			select {
			case <-s.stopCh:
				return
			case now := <-ticker.C:
				curMin := now.Unix() / 60
				if curMin == lastMinute {
					continue
				}
				lastMinute = curMin
				s.tick(now)
			}
		}
	}()
}

func (s *Scheduler) Stop() {
	s.once.Do(func() { close(s.stopCh) })
}

// Location returns the active scheduling timezone (configured cron_timezone setting or system local).
func (s *Scheduler) Location() (*time.Location, string) {
	tz := ""
	if s.store != nil {
		tz, _ = s.store.GetSetting("cron_timezone")
	}
	return ResolveLocation(tz)
}

func (s *Scheduler) tick(now time.Time) {
	loc, _ := s.Location()
	nowLocal := now.In(loc)
	jobs, err := s.store.ListCronJobs()
	if err != nil {
		return
	}
	for _, j := range jobs {
		if !j.Enabled {
			continue
		}
		if Matches(j.Schedule, nowLocal) {
			job := j
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
				defer cancel()
				_, _ = s.RunJob(ctx, job)
			}()
		}
	}
}

func (s *Scheduler) uploadBackupToStorage(ctx context.Context, storageID int64, relPath, localPath, dirPrefix, filePrefix string, keepCount int, keepLocal bool, protectedNames []string) (string, error) {
	tgt, err := s.store.GetStorageTarget(storageID)
	if err != nil {
		msg := fmt.Sprintf("指定的远程存储 (#%d) 不存在或已被删除", storageID)
		s.emit(notify.Event{
			Type:    notify.EventStorageError,
			Level:   notify.LevelError,
			Title:   "远程存储读取失败",
			Target:  fmt.Sprintf("storage#%d", storageID),
			Message: msg,
		})
		return "", errors.New(msg)
	}
	drv, err := storage.NewDriver(tgt.Provider, tgt.Config)
	if err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.emit(notify.Event{
			Type:    notify.EventStorageError,
			Level:   notify.LevelError,
			Title:   fmt.Sprintf("远程存储「%s」初始化失败", tgt.Name),
			Target:  tgt.Name,
			Message: err.Error(),
		})
		return "", err
	}
	if err := storage.UploadFile(ctx, drv, relPath, localPath); err != nil {
		_ = s.store.UpdateStorageStatus(tgt.ID, "fail", err.Error())
		s.emit(notify.Event{
			Type:    notify.EventStorageError,
			Level:   notify.LevelError,
			Title:   fmt.Sprintf("备份上传至远程存储「%s」失败", tgt.Name),
			Target:  tgt.Name + " · " + relPath,
			Message: err.Error(),
		})
		return "", fmt.Errorf("上传至远程存储「%s」失败: %w", tgt.Name, err)
	}
	_ = s.store.UpdateStorageStatus(tgt.ID, "ok", "")

	note := fmt.Sprintf("已同步至 %s (%s): %s", tgt.Name, strings.ToUpper(tgt.Provider), relPath)
	if keepCount > 0 {
		prot := make(map[string]bool, len(protectedNames))
		for _, fn := range protectedNames {
			prot[fn] = true
		}
		pruned, pErr := storage.PruneRemoteProtected(ctx, drv, dirPrefix, filePrefix, keepCount, prot)
		if pErr != nil {
			note += fmt.Sprintf("（远程清理告警: %v）", pErr)
			s.emit(notify.Event{
				Type:    notify.EventStorageError,
				Level:   notify.LevelError,
				Title:   fmt.Sprintf("远程存储「%s」滚动清理异常", tgt.Name),
				Target:  tgt.Name + " · " + dirPrefix,
				Message: pErr.Error(),
			})
		} else if pruned > 0 {
			note += fmt.Sprintf("，已清理远程旧备份 %d 份", pruned)
		}
	}
	if !keepLocal {
		_ = os.Remove(localPath)
		note += "，已自动清理本地副本"
	}
	return note, nil
}

func (s *Scheduler) emit(ev notify.Event) {
	if s.notifier != nil {
		s.notifier.Emit(ev)
	}
}

func (s *Scheduler) RunJob(ctx context.Context, j *store.CronJob) (string, error) {
	var out string
	var err error
	isBackupJob := j.JobType == "db_backup" || j.JobType == "dir_backup" || j.JobType == "site_backup"

	switch j.JobType {
	case "db_backup":
		parts := strings.SplitN(strings.TrimSpace(j.Target), ":", 2)
		if len(parts) != 2 {
			err = errors.New("数据库目标格式应为 stack:type（如 php-stack:mysql）")
		} else {
			bf, bErr := s.dbops.Backup(ctx, parts[0], parts[1], j.KeepCount)
			if bErr != nil {
				err = bErr
			} else {
				out = fmt.Sprintf("数据库备份成功: %s (%d bytes)，保留最近 %d 份", bf.File, bf.Size, j.KeepCount)
				if j.StorageID > 0 {
					localPath, rErr := s.dbops.ResolveBackupPath(bf.File)
					if rErr != nil {
						err = rErr
					} else {
						remoteNote, uErr := s.uploadBackupToStorage(
							ctx,
							j.StorageID,
							"db/"+bf.File,
							localPath,
							"db/"+bf.Stack,
							fmt.Sprintf("%s-%s-", parts[0], parts[1]),
							j.KeepCount,
							j.KeepLocal,
							nil,
						)
						if uErr != nil {
							err = uErr
						} else {
							out += "\n" + remoteNote
						}
					}
				}
			}
		}

	case "dir_backup", "site_backup":
		res, bErr := s.dbops.BackupDirectoryWithOptions(ctx, j.ID, j.Target, j.BackupMode, j.ExcludePatterns, j.KeepCount)
		if bErr != nil {
			err = bErr
		} else if res.Skipped {
			out = fmt.Sprintf("增量扫描完成（无变更，已跳过打包）\n目录: %s\n监控文件: %d 个 · 当前全量基线: %s", res.SourceDir, res.TotalFiles, res.BaseArchive)
		} else {
			if res.Mode == dbops.BackupModeIncremental {
				out = fmt.Sprintf("目录增量备份成功: %s (%d bytes)\n目录: %s\n变更统计: 新增 %d / 修改 %d / 删除 %d（总监控 %d 个文件，基线: %s）",
					res.Backup.File, res.Backup.Size, res.SourceDir, res.AddedCount, res.ModifiedCnt, res.DeletedCount, res.TotalFiles, res.BaseArchive)
			} else {
				baseHint := ""
				if j.BackupMode == dbops.BackupModeIncremental {
					baseHint = "（自动建立增量全量基线）"
				}
				out = fmt.Sprintf("目录全量备份成功%s: %s (%d bytes)\n目录: %s\n打包文件: %d 个，保留最近 %d 份",
					baseHint, res.Backup.File, res.Backup.Size, res.SourceDir, res.TotalFiles, j.KeepCount)
			}
			if j.StorageID > 0 {
				localPath, rErr := s.dbops.ResolveBackupPath(res.Backup.File)
				if rErr != nil {
					err = rErr
				} else {
					remoteNote, uErr := s.uploadBackupToStorage(
						ctx,
						j.StorageID,
						res.Backup.File,
						localPath,
						"dirs/"+res.Slug,
						res.Slug+"-",
						j.KeepCount,
						j.KeepLocal,
						res.ProtectedSet,
					)
					if uErr != nil {
						err = uErr
					} else {
						s.dbops.RecordSnapshotStorage(j.ID, res.Slug, res.Backup.Name, j.StorageID)
						out += "\n" + remoteNote
					}
				}
			}
		}

	case "url":
		targetURL := strings.TrimSpace(j.Target)
		if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
			err = errors.New("URL 必须以 http:// 或 https:// 开头")
		} else {
			reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			req, rErr := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
			if rErr != nil {
				err = rErr
			} else {
				resp, dErr := http.DefaultClient.Do(req)
				if dErr != nil {
					err = dErr
				} else {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
					_ = resp.Body.Close()
					out = fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, strings.TrimSpace(string(body)))
					if resp.StatusCode >= 400 {
						err = fmt.Errorf("HTTP %d", resp.StatusCode)
					}
				}
			}
		}

	case "docker_prune":
		cmd := exec.CommandContext(ctx, "sh", "-c", "docker image prune -f && docker builder prune -f")
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		err = cmd.Run()
		out = strings.TrimSpace(buf.String())

	case "shell":
		shellCmd := strings.TrimSpace(j.Target)
		if shellCmd == "" {
			err = errors.New("Shell 命令不能为空")
		} else {
			var cmd *exec.Cmd
			if runtime.GOOS == "windows" {
				cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", shellCmd)
			} else {
				cmd = exec.CommandContext(ctx, "bash", "-c", shellCmd)
			}
			var buf bytes.Buffer
			cmd.Stdout = &buf
			cmd.Stderr = &buf
			err = cmd.Run()
			out = strings.TrimSpace(buf.String())
		}

	default:
		err = fmt.Errorf("未知任务类型: %s", j.JobType)
	}

	status := "ok"
	if err != nil {
		status = "fail"
		if out == "" {
			out = err.Error()
		} else {
			out = out + "\nERROR: " + err.Error()
		}
		if isBackupJob {
			s.emit(notify.Event{
				Type:    notify.EventBackupFailed,
				Level:   notify.LevelError,
				Title:   fmt.Sprintf("定时备份失败：%s", j.Name),
				Target:  j.Target,
				Message: out,
			})
		}
		s.emit(notify.Event{
			Type:    notify.EventCronFailed,
			Level:   notify.LevelError,
			Title:   fmt.Sprintf("计划任务执行失败：%s", j.Name),
			Target:  fmt.Sprintf("%s (%s)", j.JobType, j.Target),
			Message: out,
		})
	} else {
		if out == "" {
			out = "执行成功"
		}
		if isBackupJob {
			s.emit(notify.Event{
				Type:    notify.EventBackupSuccess,
				Level:   notify.LevelInfo,
				Title:   fmt.Sprintf("定时备份完成：%s", j.Name),
				Target:  j.Target,
				Message: out,
			})
		}
	}
	_ = s.store.UpdateCronJobResult(j.ID, status, out)
	return out, err
}

// Validate checks a standard 5-field cron expression ("min hour dom month dow").
func Validate(expr string) error {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return errors.New("Cron 表达式必须为 5 段（分 时 日 月 周），例如 0 3 * * *")
	}
	bounds := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
	for i, f := range fields {
		if _, err := parseField(f, bounds[i][0], bounds[i][1]); err != nil {
			return fmt.Errorf("第 %d 段 (%s) 无效: %w", i+1, f, err)
		}
	}
	return nil
}

// Matches reports whether time t matches the 5-field cron expression.
func Matches(expr string, t time.Time) bool {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return false
	}
	bounds := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
	vals := [5]int{t.Minute(), t.Hour(), t.Day(), int(t.Month()), int(t.Weekday())}
	for i, f := range fields {
		set, err := parseField(f, bounds[i][0], bounds[i][1])
		if err != nil || !set[vals[i]] {
			return false
		}
	}
	return true
}

func parseField(f string, minV, maxV int) (map[int]bool, error) {
	out := make(map[int]bool)
	for _, part := range strings.Split(f, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errors.New("空分段")
		}
		step := 1
		rangeStr := part
		if strings.Contains(part, "/") {
			sp := strings.SplitN(part, "/", 2)
			rangeStr = sp[0]
			st, err := strconv.Atoi(sp[1])
			if err != nil || st <= 0 {
				return nil, errors.New("步长必须为正整数")
			}
			step = st
		}
		start, end := minV, maxV
		if rangeStr != "*" {
			if strings.Contains(rangeStr, "-") {
				rp := strings.SplitN(rangeStr, "-", 2)
				a, err1 := strconv.Atoi(rp[0])
				b, err2 := strconv.Atoi(rp[1])
				if err1 != nil || err2 != nil || a < minV || b > maxV || a > b {
					return nil, errors.New("范围越界")
				}
				start, end = a, b
			} else {
				v, err := strconv.Atoi(rangeStr)
				if err != nil || v < minV || v > maxV {
					return nil, errors.New("数值越界")
				}
				if strings.Contains(part, "/") {
					start, end = v, maxV
				} else {
					start, end = v, v
				}
			}
		}
		for v := start; v <= end; v += step {
			out[v] = true
		}
	}
	return out, nil
}

// ResolveLocation loads an IANA timezone name, falling back to time.Local when empty or invalid.
func ResolveLocation(tzName string) (*time.Location, string) {
	tz := strings.TrimSpace(tzName)
	if tz != "" && !strings.EqualFold(tz, "local") && !strings.EqualFold(tz, "system") {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc, tz
		}
	}
	name := time.Local.String()
	if name == "" || name == "Local" {
		z, _ := time.Now().Zone()
		if z != "" {
			name = z
		}
	}
	return time.Local, name
}

// FormatOffset formats t's timezone offset as UTC+08:00 / UTC-05:00.
func FormatOffset(t time.Time) string {
	_, sec := t.Zone()
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	return fmt.Sprintf("UTC%s%02d:%02d", sign, h, m)
}

// NextRun calculates the next matching timestamp strictly after `after` (in after's location).
func NextRun(expr string, after time.Time) (time.Time, bool) {
	if err := Validate(expr); err != nil {
		return time.Time{}, false
	}
	fields := strings.Fields(strings.TrimSpace(expr))
	mins, _ := parseField(fields[0], 0, 59)
	hours, _ := parseField(fields[1], 0, 23)
	doms, _ := parseField(fields[2], 1, 31)
	months, _ := parseField(fields[3], 1, 12)
	dows, _ := parseField(fields[4], 0, 6)

	cur := after.Truncate(time.Minute).Add(time.Minute)
	limit := cur.Add(366 * 24 * time.Hour)
	for cur.Before(limit) {
		if !months[int(cur.Month())] {
			cur = time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, cur.Location())
			continue
		}
		if !doms[cur.Day()] || !dows[int(cur.Weekday())] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, cur.Location())
			continue
		}
		if !hours[cur.Hour()] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, cur.Location())
			continue
		}
		if !mins[cur.Minute()] {
			cur = cur.Add(time.Minute)
			continue
		}
		return cur, true
	}
	return time.Time{}, false
}
