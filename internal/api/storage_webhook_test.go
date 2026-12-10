package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ypanel/internal/auth"
	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/docker"
	"ypanel/internal/store"
)

func TestStorageAndAlertWebhookIntegration(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      tmp,
		CaddyAdmin:   "http://127.0.0.1:2019",
		DockerSocket: "/var/run/docker.sock",
		DevMode:      true,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	am, err := auth.NewManager(st)
	if err != nil {
		t.Fatalf("auth.NewManager: %v", err)
	}
	srv := NewServer(cfg, st, am, caddy.NewManager(cfg), docker.NewClient(cfg), nil, nil)
	defer srv.Close()

	// Setup admin user & get session cookie
	setupRec := httptest.NewRecorder()
	setupReq := httptest.NewRequest(http.MethodPost, "/api/auth/setup", strings.NewReader(`{"username":"admin","password":"password123"}`))
	srv.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	cookies := setupRec.Result().Cookies()

	doAuth := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Start mock alert webhook receiver
	var mu sync.Mutex
	var events []string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		if ev, ok := m["event"].(string); ok {
			events = append(events, ev)
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	// 2. Register webhook via API
	whRec := doAuth(http.MethodPost, "/api/notifications/webhooks", `{
		"name":"Test Alert",
		"provider":"generic",
		"url":"`+hookSrv.URL+`/alert",
		"secret":"s3cr3t",
		"events":["storage.error","backup.failed"],
		"enabled":true
	}`)
	if whRec.Code != http.StatusOK {
		t.Fatalf("create webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}
	var whResp struct {
		Webhook struct {
			ID int64 `json:"id"`
		} `json:"webhook"`
	}
	_ = json.Unmarshal(whRec.Body.Bytes(), &whResp)

	// 3. Test webhook synchronously
	testWh := doAuth(http.MethodPost, "/api/notifications/webhooks/1/test", `{}`)
	if testWh.Code != http.StatusOK {
		t.Fatalf("test webhook failed: %d %s", testWh.Code, testWh.Body.String())
	}

	// 4. Create a Local storage target & verify encrypted config at rest
	backupDir := filepath.Join(tmp, "ext-nas")
	stRec := doAuth(http.MethodPost, "/api/storage", `{
		"name":"Local NAS",
		"provider":"local",
		"is_default":true,
		"config":{"base_path":"`+filepath.ToSlash(backupDir)+`"}
	}`)
	if stRec.Code != http.StatusOK {
		t.Fatalf("create storage failed: %d %s", stRec.Code, stRec.Body.String())
	}
	rawEnc, err := st.GetRawStorageConfigForTest(1)
	if err != nil || !strings.HasPrefix(rawEnc, "enc:v1:") {
		t.Fatalf("expected encrypted storage config_enc, got %q (err=%v)", rawEnc, err)
	}
	// Test healthy storage
	if r := doAuth(http.MethodPost, "/api/storage/1/test", `{}`); r.Code != http.StatusOK {
		t.Fatalf("local storage test failed: %d %s", r.Code, r.Body.String())
	}

	// 5. Create a broken WebDAV target and trigger test -> MUST emit storage.error webhook!
	badRec := doAuth(http.MethodPost, "/api/storage", `{
		"name":"Broken WebDAV",
		"provider":"webdav",
		"config":{"url":"http://127.0.0.1:1","username":"u","password":"p"}
	}`)
	if badRec.Code != http.StatusOK {
		t.Fatalf("create bad webdav failed: %d %s", badRec.Code, badRec.Body.String())
	}
	failTest := doAuth(http.MethodPost, "/api/storage/2/test", `{}`)
	if failTest.Code == http.StatusOK {
		t.Fatalf("expected broken webdav test to fail")
	}

	// Wait briefly for async webhook delivery
	deadline := time.Now().Add(3 * time.Second)
	gotStorageErr := false
	for time.Now().Before(deadline) {
		mu.Lock()
		for _, ev := range events {
			if ev == "storage.error" {
				gotStorageErr = true
			}
		}
		mu.Unlock()
		if gotStorageErr {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !gotStorageErr {
		mu.Lock()
		t.Fatalf("expected automatic storage.error webhook upon storage test failure; received=%v", events)
		mu.Unlock()
	}

	// 6. Verify CSRF still protects /api/notifications/webhooks from cross-origin POST
	csrfRec := httptest.NewRecorder()
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/notifications/webhooks", bytes.NewReader([]byte(`{}`)))
	csrfReq.Host = "panel.local:8090"
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	for _, c := range cookies {
		csrfReq.AddCookie(c)
	}
	srv.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 CSRF block on /api/notifications/webhooks, got %d", csrfRec.Code)
	}
}
