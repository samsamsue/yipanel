package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Webhook struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Provider   string   `json:"provider"` // generic | feishu | dingtalk | wecom | slack | discord | telegram
	URL        string   `json:"url"`      // for telegram, can be bot token or custom api URL
	Secret     string   `json:"secret,omitempty"`
	ChatID     string   `json:"chat_id,omitempty"` // used by telegram
	Events     []string `json:"events"`            // backup.failed, backup.success, storage.error, cron.failed, deploy.failed
	Enabled    bool     `json:"enabled"`
	LastStatus string   `json:"last_status"` // "" | ok | fail
	LastError  string   `json:"last_error"`
	LastSentAt int64    `json:"last_sent_at"`
	CreatedAt  int64    `json:"created_at"`
	UpdatedAt  int64    `json:"updated_at"`

	// Masked indicators for API display
	URLMasked string `json:"url_masked,omitempty"`
	HasSecret bool   `json:"has_secret,omitempty"`
}

// Masked returns a safe view of the webhook for API responses (redacting secret and masking URL tokens).
func (w *Webhook) Masked() *Webhook {
	if w == nil {
		return nil
	}
	cp := *w
	cp.HasSecret = strings.TrimSpace(w.Secret) != ""
	cp.Secret = ""
	cp.URLMasked = maskWebhookURL(w.URL)
	cp.URL = ""
	return &cp
}

func maskWebhookURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) <= 16 {
		return raw[:4] + "****"
	}
	// Show scheme+host prefix and last 4 chars only so tokens in path/query stay hidden
	idx := strings.Index(raw, "://")
	if idx > 0 {
		rest := raw[idx+3:]
		slash := strings.IndexByte(rest, '/')
		if slash > 0 {
			prefix := raw[:idx+3+slash+1]
			tail := raw[len(raw)-4:]
			return prefix + "****" + tail
		}
	}
	return raw[:8] + "****" + raw[len(raw)-4:]
}

type WebhookDelivery struct {
	ID         int64  `json:"id"`
	WebhookID  int64  `json:"webhook_id"`
	Webhook    string `json:"webhook_name"`
	Event      string `json:"event"`
	Title      string `json:"title"`
	Status     string `json:"status"` // ok | fail
	HTTPCode   int    `json:"http_code"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error"`
	CreatedAt  int64  `json:"created_at"`
}

func (s *Store) migrateWebhook() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS webhooks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT 'generic',
	url_enc TEXT NOT NULL DEFAULT '',
	secret_enc TEXT NOT NULL DEFAULT '',
	chat_id TEXT NOT NULL DEFAULT '',
	events_json TEXT NOT NULL DEFAULT '[]',
	enabled INTEGER NOT NULL DEFAULT 1,
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	last_sent_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS webhook_deliveries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	webhook_id INTEGER NOT NULL DEFAULT 0,
	webhook_name TEXT NOT NULL DEFAULT '',
	event TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ok',
	http_code INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wh_deliv_created ON webhook_deliveries(created_at DESC);`)
	return err
}

func (s *Store) encryptField(v string) (string, error) {
	if s.secretBox == nil || v == "" {
		return v, nil
	}
	return s.secretBox.Encrypt(v)
}

func (s *Store) decryptField(v string) string {
	if s.secretBox == nil || v == "" {
		return v
	}
	dec, err := s.secretBox.Decrypt(v)
	if err != nil {
		return v
	}
	return dec
}

func (s *Store) ListWebhooks() ([]*Webhook, error) {
	rows, err := s.db.Query(`SELECT id, name, provider, url_enc, secret_enc, chat_id, events_json, enabled, last_status, last_error, last_sent_at, created_at, updated_at FROM webhooks ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Webhook, 0)
	for rows.Next() {
		var w Webhook
		var urlEnc, secEnc, evJSON string
		var en int
		if err := rows.Scan(&w.ID, &w.Name, &w.Provider, &urlEnc, &secEnc, &w.ChatID, &evJSON, &en, &w.LastStatus, &w.LastError, &w.LastSentAt, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		w.URL = s.decryptField(urlEnc)
		w.Secret = s.decryptField(secEnc)
		w.Enabled = en == 1
		_ = json.Unmarshal([]byte(evJSON), &w.Events)
		if w.Events == nil {
			w.Events = []string{}
		}
		out = append(out, &w)
	}
	return out, rows.Err()
}

func (s *Store) GetWebhook(id int64) (*Webhook, error) {
	var w Webhook
	var urlEnc, secEnc, evJSON string
	var en int
	err := s.db.QueryRow(`SELECT id, name, provider, url_enc, secret_enc, chat_id, events_json, enabled, last_status, last_error, last_sent_at, created_at, updated_at FROM webhooks WHERE id=?`, id).
		Scan(&w.ID, &w.Name, &w.Provider, &urlEnc, &secEnc, &w.ChatID, &evJSON, &en, &w.LastStatus, &w.LastError, &w.LastSentAt, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	w.URL = s.decryptField(urlEnc)
	w.Secret = s.decryptField(secEnc)
	w.Enabled = en == 1
	_ = json.Unmarshal([]byte(evJSON), &w.Events)
	if w.Events == nil {
		w.Events = []string{}
	}
	return &w, nil
}

func (s *Store) CreateWebhook(w *Webhook) (*Webhook, error) {
	now := time.Now().Unix()
	w.CreatedAt = now
	w.UpdatedAt = now
	if w.Events == nil {
		w.Events = []string{}
	}
	urlEnc, err := s.encryptField(w.URL)
	if err != nil {
		return nil, err
	}
	secEnc, err := s.encryptField(w.Secret)
	if err != nil {
		return nil, err
	}
	evJSON, _ := json.Marshal(w.Events)
	en := 0
	if w.Enabled {
		en = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO webhooks (name, provider, url_enc, secret_enc, chat_id, events_json, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Name, w.Provider, urlEnc, secEnc, w.ChatID, string(evJSON), en, w.CreatedAt, w.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	w.ID, _ = res.LastInsertId()
	return w, nil
}

func (s *Store) UpdateWebhook(w *Webhook) error {
	w.UpdatedAt = time.Now().Unix()
	if w.Events == nil {
		w.Events = []string{}
	}
	urlEnc, err := s.encryptField(w.URL)
	if err != nil {
		return err
	}
	secEnc, err := s.encryptField(w.Secret)
	if err != nil {
		return err
	}
	evJSON, _ := json.Marshal(w.Events)
	en := 0
	if w.Enabled {
		en = 1
	}
	_, err = s.db.Exec(
		`UPDATE webhooks SET name=?, provider=?, url_enc=?, secret_enc=?, chat_id=?, events_json=?, enabled=?, updated_at=? WHERE id=?`,
		w.Name, w.Provider, urlEnc, secEnc, w.ChatID, string(evJSON), en, w.UpdatedAt, w.ID,
	)
	return err
}

func (s *Store) DeleteWebhook(id int64) error {
	_, err := s.db.Exec(`DELETE FROM webhooks WHERE id = ?`, id)
	return err
}

func (s *Store) RecordWebhookDelivery(d *WebhookDelivery) error {
	now := time.Now().Unix()
	d.CreatedAt = now
	errMsg := d.Error
	if len(errMsg) > 1000 {
		errMsg = errMsg[:1000]
	}
	_, err := s.db.Exec(
		`INSERT INTO webhook_deliveries (webhook_id, webhook_name, event, title, status, http_code, duration_ms, error, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.WebhookID, d.Webhook, d.Event, d.Title, d.Status, d.HTTPCode, d.DurationMs, errMsg, d.CreatedAt,
	)
	if d.WebhookID > 0 {
		_, _ = s.db.Exec(
			`UPDATE webhooks SET last_status=?, last_error=?, last_sent_at=? WHERE id=?`,
			d.Status, errMsg, now, d.WebhookID,
		)
	}
	// Keep latest 100 delivery rows
	_, _ = s.db.Exec(`DELETE FROM webhook_deliveries WHERE id NOT IN (SELECT id FROM webhook_deliveries ORDER BY id DESC LIMIT 100)`)
	return err
}

func (s *Store) ListWebhookDeliveries(limit int) ([]*WebhookDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(`SELECT id, webhook_id, webhook_name, event, title, status, http_code, duration_ms, error, created_at FROM webhook_deliveries ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*WebhookDelivery, 0)
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Webhook, &d.Event, &d.Title, &d.Status, &d.HTTPCode, &d.DurationMs, &d.Error, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}
