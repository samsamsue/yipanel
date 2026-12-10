package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type VolumeMount struct {
	HostPath      string `json:"host_path"`
	ContainerPath string `json:"container_path"`
	ReadOnly      bool   `json:"read_only,omitempty"`
}

type GitProject struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	RepoURL         string   `json:"repo_url"`
	Branch          string   `json:"branch"`
	RootDir         string   `json:"root_dir"`
	Framework       string   `json:"framework"`        // auto | static | node_static | node_server | php | docker
	InstallCmd      string   `json:"install_cmd"`
	BuildCmd        string   `json:"build_cmd"`
	StartCmd        string   `json:"start_cmd"`
	OutputDir       string   `json:"output_dir"`
	ContainerPort   int           `json:"container_port"`
	MemLimitMB      int           `json:"mem_limit_mb"`
	Volumes         []VolumeMount `json:"volumes"`
	PHPVersion      string   `json:"php_version"`
	RewritePreset   string   `json:"rewrite_preset"`
	EnvVars         []EnvVar `json:"env_vars"`
	GitToken        string   `json:"-"`
	HasGitToken     bool     `json:"has_git_token"`
	WebhookSecret   string   `json:"webhook_secret"`
	AutoDeploy      bool     `json:"auto_deploy"`
	SiteID          int64    `json:"site_id"`
	ActiveDeployID  int64    `json:"active_deploy_id"`
	ActiveContainer string   `json:"active_container"`
	CreatedAt       int64    `json:"created_at"`
	UpdatedAt       int64    `json:"updated_at"`
}

type Deployment struct {
	ID           int64  `json:"id"`
	ProjectID    int64  `json:"project_id"`
	Status       string `json:"status"` // queued | building | ready | failed
	Trigger      string `json:"trigger"` // manual | webhook | rollback
	CommitSHA    string `json:"commit_sha"`
	CommitMsg    string `json:"commit_msg"`
	Branch       string `json:"branch"`
	DetectedType string `json:"detected_type"`
	ReleasePath  string `json:"release_path"`
	DurationMs   int64  `json:"duration_ms"`
	ErrorMsg     string `json:"error_msg"`
	LogPath      string `json:"log_path"`
	CreatedAt    int64  `json:"created_at"`
	FinishedAt   int64  `json:"finished_at"`
}

func (s *Store) migrateDeploy() error {
	schema := `
	CREATE TABLE IF NOT EXISTS git_projects (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		repo_url TEXT NOT NULL,
		branch TEXT NOT NULL DEFAULT 'main',
		root_dir TEXT NOT NULL DEFAULT '',
		framework TEXT NOT NULL DEFAULT 'auto',
		install_cmd TEXT NOT NULL DEFAULT '',
		build_cmd TEXT NOT NULL DEFAULT '',
		start_cmd TEXT NOT NULL DEFAULT '',
		output_dir TEXT NOT NULL DEFAULT 'dist',
		container_port INTEGER NOT NULL DEFAULT 3000,
		mem_limit_mb INTEGER NOT NULL DEFAULT 512,
		volumes_json TEXT NOT NULL DEFAULT '[]',
		php_version TEXT NOT NULL DEFAULT '8.2',
		rewrite_preset TEXT NOT NULL DEFAULT 'default',
		env_json TEXT NOT NULL DEFAULT '[]',
		git_token TEXT NOT NULL DEFAULT '',
		webhook_secret TEXT NOT NULL DEFAULT '',
		auto_deploy INTEGER NOT NULL DEFAULT 1,
		site_id INTEGER NOT NULL DEFAULT 0,
		active_deploy_id INTEGER NOT NULL DEFAULT 0,
		active_container TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS deployments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'queued',
		trigger TEXT NOT NULL DEFAULT 'manual',
		commit_sha TEXT NOT NULL DEFAULT '',
		commit_msg TEXT NOT NULL DEFAULT '',
		branch TEXT NOT NULL DEFAULT '',
		detected_type TEXT NOT NULL DEFAULT '',
		release_path TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER NOT NULL DEFAULT 0,
		error_msg TEXT NOT NULL DEFAULT '',
		log_path TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		finished_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS idx_deployments_proj ON deployments(project_id, id DESC);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// Seamless migration for existing DBs created before start_cmd was added
	_, _ = s.db.Exec(`ALTER TABLE git_projects ADD COLUMN start_cmd TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE git_projects ADD COLUMN mem_limit_mb INTEGER NOT NULL DEFAULT 512`)
	_, _ = s.db.Exec(`ALTER TABLE git_projects ADD COLUMN volumes_json TEXT NOT NULL DEFAULT '[]'`)
	return nil
}

func scanGitProject(scanner interface{ Scan(dest ...any) error }) (*GitProject, error) {
	var p GitProject
	var envJSON, volJSON string
	var autoDep int
	if err := scanner.Scan(
		&p.ID, &p.Name, &p.RepoURL, &p.Branch, &p.RootDir, &p.Framework,
		&p.InstallCmd, &p.BuildCmd, &p.StartCmd, &p.OutputDir, &p.ContainerPort, &p.MemLimitMB, &volJSON, &p.PHPVersion, &p.RewritePreset,
		&envJSON, &p.GitToken, &p.WebhookSecret, &autoDep,
		&p.SiteID, &p.ActiveDeployID, &p.ActiveContainer, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if p.MemLimitMB <= 0 {
		p.MemLimitMB = 512
	}
	p.AutoDeploy = autoDep == 1
	p.HasGitToken = p.GitToken != ""
	_ = json.Unmarshal([]byte(envJSON), &p.EnvVars)
	if p.EnvVars == nil {
		p.EnvVars = []EnvVar{}
	}
	_ = json.Unmarshal([]byte(volJSON), &p.Volumes)
	if p.Volumes == nil {
		p.Volumes = []VolumeMount{}
	}
	return &p, nil
}

func (s *Store) ListGitProjects() ([]*GitProject, error) {
	rows, err := s.db.Query(`
		SELECT id, name, repo_url, branch, root_dir, framework,
			install_cmd, build_cmd, start_cmd, output_dir, container_port, mem_limit_mb, volumes_json, php_version, rewrite_preset,
			env_json, git_token, webhook_secret, auto_deploy,
			site_id, active_deploy_id, active_container, created_at, updated_at
		FROM git_projects ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*GitProject, 0)
	for rows.Next() {
		p, err := scanGitProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetGitProject(id int64) (*GitProject, error) {
	row := s.db.QueryRow(`
		SELECT id, name, repo_url, branch, root_dir, framework,
			install_cmd, build_cmd, start_cmd, output_dir, container_port, mem_limit_mb, volumes_json, php_version, rewrite_preset,
			env_json, git_token, webhook_secret, auto_deploy,
			site_id, active_deploy_id, active_container, created_at, updated_at
		FROM git_projects WHERE id = ?`, id)
	p, err := scanGitProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) CreateGitProject(p *GitProject) (*GitProject, error) {
	now := time.Now().Unix()
	if p.MemLimitMB <= 0 {
		p.MemLimitMB = 512
	}
	envJSON, _ := json.Marshal(p.EnvVars)
	volJSON, _ := json.Marshal(p.Volumes)
	autoDep := 0
	if p.AutoDeploy {
		autoDep = 1
	}
	res, err := s.db.Exec(`
		INSERT INTO git_projects (
			name, repo_url, branch, root_dir, framework,
			install_cmd, build_cmd, start_cmd, output_dir, container_port, mem_limit_mb, volumes_json, php_version, rewrite_preset,
			env_json, git_token, webhook_secret, auto_deploy,
			site_id, active_deploy_id, active_container, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.RepoURL, p.Branch, p.RootDir, p.Framework,
		p.InstallCmd, p.BuildCmd, p.StartCmd, p.OutputDir, p.ContainerPort, p.MemLimitMB, string(volJSON), p.PHPVersion, p.RewritePreset,
		string(envJSON), p.GitToken, p.WebhookSecret, autoDep,
		p.SiteID, p.ActiveDeployID, p.ActiveContainer, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	p.ID = id
	p.HasGitToken = p.GitToken != ""
	p.CreatedAt = now
	p.UpdatedAt = now
	return p, nil
}

func (s *Store) UpdateGitProject(p *GitProject) error {
	now := time.Now().Unix()
	if p.MemLimitMB <= 0 {
		p.MemLimitMB = 512
	}
	envJSON, _ := json.Marshal(p.EnvVars)
	volJSON, _ := json.Marshal(p.Volumes)
	autoDep := 0
	if p.AutoDeploy {
		autoDep = 1
	}
	res, err := s.db.Exec(`
		UPDATE git_projects SET
			name=?, repo_url=?, branch=?, root_dir=?, framework=?,
			install_cmd=?, build_cmd=?, start_cmd=?, output_dir=?, container_port=?, mem_limit_mb=?, volumes_json=?, php_version=?, rewrite_preset=?,
			env_json=?, git_token=?, webhook_secret=?, auto_deploy=?,
			site_id=?, active_deploy_id=?, active_container=?, updated_at=?
		WHERE id=?`,
		p.Name, p.RepoURL, p.Branch, p.RootDir, p.Framework,
		p.InstallCmd, p.BuildCmd, p.StartCmd, p.OutputDir, p.ContainerPort, p.MemLimitMB, string(volJSON), p.PHPVersion, p.RewritePreset,
		string(envJSON), p.GitToken, p.WebhookSecret, autoDep,
		p.SiteID, p.ActiveDeployID, p.ActiveContainer, now, p.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	p.HasGitToken = p.GitToken != ""
	p.UpdatedAt = now
	return nil
}

func (s *Store) DeleteGitProject(id int64) error {
	_, _ = s.db.Exec(`DELETE FROM deployments WHERE project_id = ?`, id)
	res, err := s.db.Exec(`DELETE FROM git_projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Deployments ---

func scanDeployment(scanner interface{ Scan(dest ...any) error }) (*Deployment, error) {
	var d Deployment
	err := scanner.Scan(
		&d.ID, &d.ProjectID, &d.Status, &d.Trigger,
		&d.CommitSHA, &d.CommitMsg, &d.Branch, &d.DetectedType,
		&d.ReleasePath, &d.DurationMs, &d.ErrorMsg, &d.LogPath,
		&d.CreatedAt, &d.FinishedAt,
	)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) CreateDeployment(d *Deployment) (*Deployment, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(`
		INSERT INTO deployments (
			project_id, status, trigger, commit_sha, commit_msg, branch,
			detected_type, release_path, duration_ms, error_msg, log_path, created_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ProjectID, d.Status, d.Trigger, d.CommitSHA, d.CommitMsg, d.Branch,
		d.DetectedType, d.ReleasePath, d.DurationMs, d.ErrorMsg, d.LogPath, now, d.FinishedAt,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	d.ID = id
	d.CreatedAt = now
	return d, nil
}

func (s *Store) UpdateDeployment(d *Deployment) error {
	_, err := s.db.Exec(`
		UPDATE deployments SET
			status=?, commit_sha=?, commit_msg=?, branch=?, detected_type=?,
			release_path=?, duration_ms=?, error_msg=?, log_path=?, finished_at=?
		WHERE id=?`,
		d.Status, d.CommitSHA, d.CommitMsg, d.Branch, d.DetectedType,
		d.ReleasePath, d.DurationMs, d.ErrorMsg, d.LogPath, d.FinishedAt, d.ID,
	)
	return err
}

func (s *Store) GetDeployment(id int64) (*Deployment, error) {
	row := s.db.QueryRow(`
		SELECT id, project_id, status, trigger, commit_sha, commit_msg, branch,
			detected_type, release_path, duration_ms, error_msg, log_path, created_at, finished_at
		FROM deployments WHERE id = ?`, id)
	d, err := scanDeployment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

func (s *Store) ListDeployments(projectID int64, limit int) ([]*Deployment, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(`
		SELECT id, project_id, status, trigger, commit_sha, commit_msg, branch,
			detected_type, release_path, duration_ms, error_msg, log_path, created_at, finished_at
		FROM deployments WHERE project_id = ? ORDER BY id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Deployment, 0)
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
