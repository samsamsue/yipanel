package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ypanel/internal/auth"
)

func TestV1_2FALifecycleAndPanelBackupRestore(t *testing.T) {
	srv, _, _ := newTestServer(t)

	// 1. Setup admin
	rec := doReq(srv, http.MethodPost, "/api/auth/setup", map[string]string{"username": "admin", "password": "password123"}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()

	// 2. Setup 2FA & enable
	rec = doReq(srv, http.MethodPost, "/api/auth/2fa/setup", map[string]string{}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		Secret     string `json:"secret"`
		OTPAuthURI string `json:"otpauth_uri"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	code, err := auth.TOTPCode(setupResp.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec = doReq(srv, http.MethodPost, "/api/auth/2fa/enable", map[string]string{
		"secret":   setupResp.Secret,
		"code":     code,
		"password": "password123",
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa enable failed: %d %s", rec.Code, rec.Body.String())
	}
	var enResp struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &enResp)
	if len(enResp.RecoveryCodes) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(enResp.RecoveryCodes))
	}

	// 3. Login without TOTP should return totp_required: true without cookie
	rec = doReq(srv, http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": "password123"}, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"totp_required":true`) {
		t.Fatalf("expected totp_required, got %d %s", rec.Code, rec.Body.String())
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("should not issue session cookie before 2FA verification")
	}

	// 4. Login with one-time recovery code succeeds
	rec = doReq(srv, http.MethodPost, "/api/auth/login", map[string]string{
		"username":  "admin",
		"password":  "password123",
		"totp_code": enResp.RecoveryCodes[0],
	}, nil, nil)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("recovery login failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Save panel_domain & acme_email, export backup, mutate, then restore via multipart
	rec = doReq(srv, http.MethodPut, "/api/settings", map[string]string{
		"acme_email":   "before@example.com",
		"panel_domain": "panel.example.com",
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save settings failed: %d %s", rec.Code, rec.Body.String())
	}

	reqExp := httptest.NewRequest(http.MethodGet, "/api/system/backup/export", nil)
	for _, c := range cookies {
		reqExp.AddCookie(c)
	}
	recExp := httptest.NewRecorder()
	srv.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusOK || recExp.Body.Len() < 100 {
		t.Fatalf("backup export failed: %d size=%d", recExp.Code, recExp.Body.Len())
	}
	archiveBytes := append([]byte(nil), recExp.Body.Bytes()...)

	// Mutate setting after export
	_ = doReq(srv, http.MethodPut, "/api/settings", map[string]string{"acme_email": "after@example.com"}, cookies, nil)

	// Upload archive to restore endpoint
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("password", "password123")
	fw, _ := mw.CreateFormFile("file", "backup.tar.gz")
	_, _ = io.Copy(fw, bytes.NewReader(archiveBytes))
	_ = mw.Close()

	reqRest := httptest.NewRequest(http.MethodPost, "/api/system/backup/restore", &mpBuf)
	reqRest.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range cookies {
		reqRest.AddCookie(c)
	}
	recRest := httptest.NewRecorder()
	srv.ServeHTTP(recRest, reqRest)
	if recRest.Code != http.StatusOK {
		t.Fatalf("backup restore failed: %d %s", recRest.Code, recRest.Body.String())
	}

	// Verify acme_email & panel_domain reverted cleanly
	recGet := doReq(srv, http.MethodGet, "/api/settings", nil, cookies, nil)
	if !strings.Contains(recGet.Body.String(), `"before@example.com"`) || !strings.Contains(recGet.Body.String(), `"panel.example.com"`) {
		t.Fatalf("expected restored settings, got %s", recGet.Body.String())
	}

	// 6. Verify monitor & firewall endpoints return 200
	recMon := doReq(srv, http.MethodGet, "/api/monitor/status", nil, cookies, nil)
	if recMon.Code != http.StatusOK {
		t.Fatalf("monitor status failed: %d %s", recMon.Code, recMon.Body.String())
	}
	recFW := doReq(srv, http.MethodGet, "/api/firewall", nil, cookies, nil)
	if recFW.Code != http.StatusOK {
		t.Fatalf("firewall inspect failed: %d %s", recFW.Code, recFW.Body.String())
	}
}
