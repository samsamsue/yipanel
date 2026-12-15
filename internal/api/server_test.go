package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"ypanel/internal/auth"
	"ypanel/internal/caddy"
	"ypanel/internal/config"
	"ypanel/internal/deploy"
	"ypanel/internal/docker"
	"ypanel/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      dir,
		CaddyAdmin:   "http://127.0.0.1:1", // offline during test
		DockerSocket: "/nonexistent.sock",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	am, err := auth.NewManager(st)
	if err != nil {
		t.Fatal(err)
	}
	cm := caddy.NewManager(cfg)
	dc := docker.NewClient(cfg)
	de := deploy.NewEngine(cfg, st, cm, dc)
	t.Cleanup(de.Stop)

	fakeFS := fstest.MapFS{"index.html": {Data: []byte("<html>ok</html>")}}
	srv := NewServer(cfg, st, am, cm, dc, de, fakeFS)
	t.Cleanup(srv.Close)
	return srv, st, cfg
}

func doReq(srv http.Handler, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "http://panel.local"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestAPIIntegrationAuthCSRFEncryptionAndModules(t *testing.T) {
	srv, st, _ := newTestServer(t)

	// 1. Setup admin account
	rec := doReq(srv, http.MethodPost, "/api/auth/setup", map[string]string{
		"username": "admin",
		"password": "StrongPassword123!",
	}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed (%d): %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after setup")
	}

	// 2. Cross-origin CSRF POST must be blocked with 403
	csrfRec := doReq(srv, http.MethodPut, "/api/settings", map[string]string{"mirror_mode": "cn"}, cookies, map[string]string{
		"Origin": "https://evil.example.com",
	})
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin CSRF request, got %d: %s", csrfRec.Code, csrfRec.Body.String())
	}

	// 3. Same-origin settings save encrypts secrets at rest in SQLite
	setRec := doReq(srv, http.MethodPut, "/api/settings", map[string]string{
		"cf_api_token": "cf_live_token_987654321",
		"mirror_mode":  "cn",
	}, cookies, map[string]string{"Origin": "http://panel.local"})
	if setRec.Code != http.StatusOK {
		t.Fatalf("settings update failed (%d): %s", setRec.Code, setRec.Body.String())
	}
	rawVal, err := st.GetRawSettingForTest("cf_api_token")
	if err != nil || !strings.HasPrefix(rawVal, "enc:v1:") {
		t.Fatalf("expected cf_api_token encrypted at rest with enc:v1:, got %q (err=%v)", rawVal, err)
	}
	decVal, err := st.GetSetting("cf_api_token")
	if err != nil || decVal != "cf_live_token_987654321" {
		t.Fatalf("expected transparent decrypt, got %q (err=%v)", decVal, err)
	}

	// 4. System metrics endpoint responds cleanly
	mRec := doReq(srv, http.MethodGet, "/api/system/metrics", nil, cookies, nil)
	if mRec.Code != http.StatusOK {
		t.Fatalf("metrics failed (%d): %s", mRec.Code, mRec.Body.String())
	}

	// 5. File Manager sandbox blocks escaping & permits www writes
	badFile := doReq(srv, http.MethodGet, "/api/files/list?path=data", nil, cookies, nil)
	if badFile.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for accessing data/ via file manager, got %d", badFile.Code)
	}
	okFile := doReq(srv, http.MethodPut, "/api/files/content", map[string]string{
		"path":    "www/hello.txt",
		"content": "hello ypanel",
	}, cookies, nil)
	if okFile.Code != http.StatusOK {
		t.Fatalf("file write failed (%d): %s", okFile.Code, okFile.Body.String())
	}

	// 6. Cron job CRUD
	cRec := doReq(srv, http.MethodPost, "/api/cron", map[string]any{
		"name":       "Daily Backup",
		"schedule":   "0 3 * * *",
		"job_type":   "db_backup",
		"target":     "demo:mysql",
		"keep_count": 7,
		"enabled":    true,
	}, cookies, nil)
	if cRec.Code != http.StatusOK {
		t.Fatalf("cron create failed (%d): %s", cRec.Code, cRec.Body.String())
	}
}

func TestPanelThemeSettings(t *testing.T) {
	srv, _, _ := newTestServer(t)

	// Setup admin
	rec := doReq(srv, http.MethodPost, "/api/auth/setup", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()

	// Default appearance exposed on /api/auth/status
	stRec := doReq(srv, http.MethodGet, "/api/auth/status", nil, nil, nil)
	var stBody map[string]any
	_ = json.Unmarshal(stRec.Body.Bytes(), &stBody)
	if stBody["panel_theme"] != "slate" || stBody["panel_sidebar_style"] != "light" || stBody["panel_title"] != "" {
		t.Fatalf("unexpected default appearance: %+v", stBody)
	}

	// Reject invalid theme & sidebar style & overly long title
	badTheme := doReq(srv, http.MethodPut, "/api/settings", map[string]string{"panel_theme": "neon-rainbow"}, cookies, nil)
	if badTheme.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid theme, got %d", badTheme.Code)
	}
	badSidebar := doReq(srv, http.MethodPut, "/api/settings", map[string]string{"panel_sidebar_style": "glass"}, cookies, nil)
	if badSidebar.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid sidebar style, got %d", badSidebar.Code)
	}
	longTitle := doReq(srv, http.MethodPut, "/api/settings", map[string]string{"panel_title": strings.Repeat("服", 33)}, cookies, nil)
	if longTitle.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for title > 32 runes, got %d", longTitle.Code)
	}

	// Save valid theme + dark sidebar + server label
	okRec := doReq(srv, http.MethodPut, "/api/settings", map[string]string{
		"panel_theme":         "emerald",
		"panel_sidebar_style": "dark",
		"panel_title":         "广州 · yiuios",
	}, cookies, nil)
	if okRec.Code != http.StatusOK {
		t.Fatalf("save theme failed (%d): %s", okRec.Code, okRec.Body.String())
	}

	// Verify both /api/auth/status and /api/settings return updated values
	stRec2 := doReq(srv, http.MethodGet, "/api/auth/status", nil, nil, nil)
	var stBody2 map[string]any
	_ = json.Unmarshal(stRec2.Body.Bytes(), &stBody2)
	if stBody2["panel_theme"] != "emerald" || stBody2["panel_sidebar_style"] != "dark" || stBody2["panel_title"] != "广州 · yiuios" {
		t.Fatalf("auth/status did not reflect saved appearance: %+v", stBody2)
	}

	getRec := doReq(srv, http.MethodGet, "/api/settings", nil, cookies, nil)
	var getBody map[string]any
	_ = json.Unmarshal(getRec.Body.Bytes(), &getBody)
	if getBody["panel_theme"] != "emerald" || getBody["panel_sidebar_style"] != "dark" || getBody["panel_title"] != "广州 · yiuios" {
		t.Fatalf("settings did not reflect saved appearance: %+v", getBody)
	}

	// Custom hex color validation & persistence
	badHex := doReq(srv, http.MethodPut, "/api/settings", map[string]string{
		"panel_theme":        "custom",
		"panel_custom_color": "not-a-hex",
	}, cookies, nil)
	if badHex.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid custom color, got %d", badHex.Code)
	}

	okCustom := doReq(srv, http.MethodPut, "/api/settings", map[string]string{
		"panel_theme":        "custom",
		"panel_custom_color": "#1677FF",
	}, cookies, nil)
	if okCustom.Code != http.StatusOK {
		t.Fatalf("save custom color failed (%d): %s", okCustom.Code, okCustom.Body.String())
	}

	stRec3 := doReq(srv, http.MethodGet, "/api/auth/status", nil, nil, nil)
	var stBody3 map[string]any
	_ = json.Unmarshal(stRec3.Body.Bytes(), &stBody3)
	if stBody3["panel_theme"] != "custom" || stBody3["panel_custom_color"] != "#1677ff" {
		t.Fatalf("auth/status did not reflect custom color: %+v", stBody3)
	}
}
