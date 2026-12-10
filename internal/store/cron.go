package store

import (
	"database/sql"
	"strings"
	"time"
)

type CronJob struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Schedule        string `json:"schedule"`         // 5-field cron: "0 3 * * *"
	JobType         string `json:"job_type"`         // db_backup | dir_backup | site_backup | url | shell | docker_prune
	Target          string `json:"target"`           // stack:type | /abs/dir/path | https://... | shell cmd
	BackupMode      string `json:"backup_mode"`      // full | incremental (for dir_backup / site_backup)
	ExcludePatterns string `json:"exclude_patterns"` // optional comma-separated patterns, e.g. "node_modules,.git,*.log"
	KeepCount       int    `json:"keep_count"`       // rolling retention count (local & remote)
	StorageID       int64  `json:"storage_id"`       // 0 = local only; >0 = upload to remote storage target
	KeepLocal       bool   `json:"keep_local"`       // true = keep local copy alongside remote; false = delete local after remote upload
	Enabled         bool   `json:"enabled"`
	LastStatus      string `json:"last_status"`
	LastRunAt       int64  `json:"last_run_at"`
	LastOutput      string `json:"last_output"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

func (s *Store) migrateCron() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS cron_jobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    schedule TEXT NOT NULL,
    job_type TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    backup_mode TEXT NOT NULL DEFAULT 'full',
    exclude_patterns TEXT NOT NULL DEFAULT '',
    keep_count INTEGER NOT NULL DEFAULT 7,
    storage_id INTEGER NOT NULL DEFAULT 0,
    keep_local INTEGER NOT NULL DEFAULT 1,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_status TEXT NOT NULL DEFAULT '',
    last_run_at INTEGER NOT NULL DEFAULT 0,
    last_output TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);`)
	if err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE cron_jobs ADD COLUMN storage_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE cron_jobs ADD COLUMN keep_local INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE cron_jobs ADD COLUMN backup_mode TEXT NOT NULL DEFAULT 'full'`,
		`ALTER TABLE cron_jobs ADD COLUMN exclude_patterns TEXT NOT NULL DEFAULT ''`,
	} {
		if _, aErr := s.db.Exec(stmt); aErr != nil && !strings.Contains(strings.ToLower(aErr.Error()), "duplicate column") {
			return aErr
		}
	}
	return nil
}

func (s *Store) ListCronJobs() ([]*CronJob, error) {
	rows, err := s.db.Query(`SELECT id, name, schedule, job_type, target, backup_mode, exclude_patterns, keep_count, storage_id, keep_local, enabled, last_status, last_run_at, last_output, created_at, updated_at FROM cron_jobs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*CronJob, 0)
	for rows.Next() {
		var j CronJob
		var en, kl int
		if err := rows.Scan(&j.ID, &j.Name, &j.Schedule, &j.JobType, &j.Target, &j.BackupMode, &j.ExcludePatterns, &j.KeepCount, &j.StorageID, &kl, &en, &j.LastStatus, &j.LastRunAt, &j.LastOutput, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		if j.BackupMode == "" {
			j.BackupMode = "full"
		}
		j.Enabled = en == 1
		j.KeepLocal = kl == 1
		out = append(out, &j)
	}
	return out, rows.Err()
}

func (s *Store) GetCronJob(id int64) (*CronJob, error) {
	var j CronJob
	var en, kl int
	err := s.db.QueryRow(`SELECT id, name, schedule, job_type, target, backup_mode, exclude_patterns, keep_count, storage_id, keep_local, enabled, last_status, last_run_at, last_output, created_at, updated_at FROM cron_jobs WHERE id=?`, id).
		Scan(&j.ID, &j.Name, &j.Schedule, &j.JobType, &j.Target, &j.BackupMode, &j.ExcludePatterns, &j.KeepCount, &j.StorageID, &kl, &en, &j.LastStatus, &j.LastRunAt, &j.LastOutput, &j.CreatedAt, &j.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if j.BackupMode == "" {
		j.BackupMode = "full"
	}
	j.Enabled = en == 1
	j.KeepLocal = kl == 1
	return &j, nil
}

func (s *Store) CreateCronJob(j *CronJob) (*CronJob, error) {
	now := time.Now().Unix()
	j.CreatedAt = now
	j.UpdatedAt = now
	if j.KeepCount <= 0 {
		j.KeepCount = 7
	}
	if j.BackupMode != "incremental" {
		j.BackupMode = "full"
	}
	if j.StorageID <= 0 {
		j.KeepLocal = true
	}
	en := 0
	if j.Enabled {
		en = 1
	}
	kl := 0
	if j.KeepLocal {
		kl = 1
	}
	res, err := s.db.Exec(`INSERT INTO cron_jobs (name, schedule, job_type, target, backup_mode, exclude_patterns, keep_count, storage_id, keep_local, enabled, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.Name, j.Schedule, j.JobType, j.Target, j.BackupMode, j.ExcludePatterns, j.KeepCount, j.StorageID, kl, en, j.CreatedAt, j.UpdatedAt)
	if err != nil {
		return nil, err
	}
	j.ID, _ = res.LastInsertId()
	return j, nil
}

func (s *Store) UpdateCronJob(j *CronJob) error {
	j.UpdatedAt = time.Now().Unix()
	if j.BackupMode != "incremental" {
		j.BackupMode = "full"
	}
	if j.StorageID <= 0 {
		j.KeepLocal = true
	}
	en := 0
	if j.Enabled {
		en = 1
	}
	kl := 0
	if j.KeepLocal {
		kl = 1
	}
	_, err := s.db.Exec(`UPDATE cron_jobs SET name=?, schedule=?, job_type=?, target=?, backup_mode=?, exclude_patterns=?, keep_count=?, storage_id=?, keep_local=?, enabled=?, updated_at=? WHERE id=?`,
		j.Name, j.Schedule, j.JobType, j.Target, j.BackupMode, j.ExcludePatterns, j.KeepCount, j.StorageID, kl, en, j.UpdatedAt, j.ID)
	return err
}

func (s *Store) UpdateCronJobResult(id int64, status, output string) error {
	if len(output) > 4000 {
		output = output[len(output)-4000:]
	}
	_, err := s.db.Exec(`UPDATE cron_jobs SET last_status=?, last_run_at=?, last_output=? WHERE id=?`,
		status, time.Now().Unix(), output, id)
	return err
}

func (s *Store) DeleteCronJob(id int64) error {
	_, err := s.db.Exec(`DELETE FROM cron_jobs WHERE id=?`, id)
	return err
}
