package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ypanel/internal/storage"
)

type StorageTarget struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Provider    string         `json:"provider"` // s3 | webdav | sftp | local
	IsDefault   bool           `json:"is_default"`
	Config      storage.Config `json:"config"`
	LastStatus  string         `json:"last_status"` // "" | ok | fail
	LastError   string         `json:"last_error"`
	LastCheckAt int64          `json:"last_check_at"`
	CreatedAt   int64          `json:"created_at"`
	UpdatedAt   int64          `json:"updated_at"`
}

// Masked returns a copy whose config secrets are redacted for frontend display.
func (t *StorageTarget) Masked() *StorageTarget {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Config = t.Config.Masked()
	return &cp
}

func (s *Store) migrateStorage() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS storage_targets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	provider TEXT NOT NULL,
	is_default INTEGER NOT NULL DEFAULT 0,
	config_enc TEXT NOT NULL DEFAULT '{}',
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	last_check_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);`)
	return err
}

func (s *Store) encodeStorageConfig(cfg storage.Config) (string, error) {
	// Clear read-only masked flags before persisting
	cfg.HasSecretKey = false
	cfg.HasPassword = false
	cfg.HasPrivateKey = false
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	if s.secretBox != nil {
		enc, err := s.secretBox.Encrypt(string(raw))
		if err != nil {
			return "", err
		}
		return enc, nil
	}
	return string(raw), nil
}

func (s *Store) decodeStorageConfig(stored string) (storage.Config, error) {
	var cfg storage.Config
	plain := stored
	if s.secretBox != nil && plain != "" {
		dec, err := s.secretBox.Decrypt(plain)
		if err != nil {
			return cfg, err
		}
		plain = dec
	}
	if plain == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (s *Store) ListStorageTargets() ([]*StorageTarget, error) {
	rows, err := s.db.Query(`SELECT id, name, provider, is_default, config_enc, last_status, last_error, last_check_at, created_at, updated_at FROM storage_targets ORDER BY is_default DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*StorageTarget, 0)
	for rows.Next() {
		var t StorageTarget
		var def int
		var cfgEnc string
		if err := rows.Scan(&t.ID, &t.Name, &t.Provider, &def, &cfgEnc, &t.LastStatus, &t.LastError, &t.LastCheckAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.IsDefault = def == 1
		if cfg, err := s.decodeStorageConfig(cfgEnc); err == nil {
			t.Config = cfg
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

func (s *Store) GetStorageTarget(id int64) (*StorageTarget, error) {
	var t StorageTarget
	var def int
	var cfgEnc string
	err := s.db.QueryRow(`SELECT id, name, provider, is_default, config_enc, last_status, last_error, last_check_at, created_at, updated_at FROM storage_targets WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Provider, &def, &cfgEnc, &t.LastStatus, &t.LastError, &t.LastCheckAt, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.IsDefault = def == 1
	cfg, err := s.decodeStorageConfig(cfgEnc)
	if err != nil {
		return nil, err
	}
	t.Config = cfg
	return &t, nil
}

func (s *Store) GetDefaultStorageTarget() (*StorageTarget, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM storage_targets WHERE is_default = 1 ORDER BY id DESC LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetStorageTarget(id)
}

func (s *Store) CreateStorageTarget(t *StorageTarget) (*StorageTarget, error) {
	now := time.Now().Unix()
	t.CreatedAt = now
	t.UpdatedAt = now
	cfgEnc, err := s.encodeStorageConfig(t.Config)
	if err != nil {
		return nil, err
	}
	if t.IsDefault {
		_, _ = s.db.Exec(`UPDATE storage_targets SET is_default = 0`)
	}
	def := 0
	if t.IsDefault {
		def = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO storage_targets (name, provider, is_default, config_enc, last_status, last_error, last_check_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Name, t.Provider, def, cfgEnc, t.LastStatus, t.LastError, t.LastCheckAt, t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.ID, _ = res.LastInsertId()
	return t, nil
}

func (s *Store) UpdateStorageTarget(t *StorageTarget) error {
	t.UpdatedAt = time.Now().Unix()
	cfgEnc, err := s.encodeStorageConfig(t.Config)
	if err != nil {
		return err
	}
	if t.IsDefault {
		_, _ = s.db.Exec(`UPDATE storage_targets SET is_default = 0 WHERE id != ?`, t.ID)
	}
	def := 0
	if t.IsDefault {
		def = 1
	}
	_, err = s.db.Exec(
		`UPDATE storage_targets SET name=?, provider=?, is_default=?, config_enc=?, updated_at=? WHERE id=?`,
		t.Name, t.Provider, def, cfgEnc, t.UpdatedAt, t.ID,
	)
	return err
}

func (s *Store) SetDefaultStorageTarget(id int64) error {
	if _, err := s.db.Exec(`UPDATE storage_targets SET is_default = 0`); err != nil {
		return err
	}
	if id <= 0 {
		return nil
	}
	_, err := s.db.Exec(`UPDATE storage_targets SET is_default = 1, updated_at = ? WHERE id = ?`, time.Now().Unix(), id)
	return err
}

func (s *Store) UpdateStorageStatus(id int64, status, errMsg string) error {
	if len(errMsg) > 1000 {
		errMsg = errMsg[:1000]
	}
	_, err := s.db.Exec(
		`UPDATE storage_targets SET last_status=?, last_error=?, last_check_at=? WHERE id=?`,
		status, errMsg, time.Now().Unix(), id,
	)
	return err
}

func (s *Store) DeleteStorageTarget(id int64) error {
	// Reset any cron jobs pointing to this storage back to local-only
	_, _ = s.db.Exec(`UPDATE cron_jobs SET storage_id = 0, keep_local = 1 WHERE storage_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM storage_targets WHERE id = ?`, id)
	return err
}

// GetRawStorageConfigForTest exposes the raw stored ciphertext for encryption unit tests.
func (s *Store) GetRawStorageConfigForTest(id int64) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT config_enc FROM storage_targets WHERE id = ?`, id).Scan(&v)
	return v, err
}
