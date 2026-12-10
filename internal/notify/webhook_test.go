package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ypanel/internal/store"
)

func TestWebhookDispatchHMACAndFiltering(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	var mu sync.Mutex
	var received []map[string]any
	var lastSig string
	var lastEventHdr string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		lastSig = r.Header.Get("X-YiPanel-Signature-256")
		lastEventHdr = r.Header.Get("X-YiPanel-Event")

		// Verify HMAC signature
		mac := hmac.New(sha256.New, []byte("my-webhook-secret"))
		mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if lastSig != expected {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		received = append(received, m)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	wh, err := st.CreateWebhook(&store.Webhook{
		Name:     "Ops Alert",
		Provider: "generic",
		URL:      srv.URL + "/hook?token=secret123",
		Secret:   "my-webhook-secret",
		Events:   []string{EventBackupFailed, EventStorageError},
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}
	if !strings.Contains(wh.Masked().URLMasked, "****") || wh.Masked().Secret != "" {
		t.Fatalf("expected masked URL and empty secret, got %+v", wh.Masked())
	}

	disp := NewDispatcher(st)

	// 1. Subscribed event should trigger
	disp.EmitSync(context.Background(), Event{
		Type:    EventStorageError,
		Title:   "S3 上传失败",
		Target:  "r2-prod",
		Message: "connection timeout",
		Time:    time.Now(),
	})

	// 2. Unsubscribed event should NOT trigger
	disp.EmitSync(context.Background(), Event{
		Type:    EventBackupSuccess,
		Title:   "备份成功",
		Target:  "app:mysql",
		Message: "ok",
		Time:    time.Now(),
	})

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 {
		t.Fatalf("expected exactly 1 delivered event, got %d", len(received))
	}
	if lastEventHdr != EventStorageError || received[0]["event"] != EventStorageError {
		t.Fatalf("unexpected event payload: %+v", received[0])
	}

	delivs, err := st.ListWebhookDeliveries(10)
	if err != nil || len(delivs) != 1 || delivs[0].Status != "ok" || delivs[0].HTTPCode != 200 {
		t.Fatalf("unexpected delivery log: %+v (err=%v)", delivs, err)
	}
}

func TestProviderErrorDetectionDingTalk(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "dt.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	var sawSign bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawSign = r.URL.Query().Get("sign") != "" && r.URL.Query().Get("timestamp") != ""
		// DingTalk returns HTTP 200 even on business error (errcode != 0)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"sign not match"}`))
	}))
	defer srv.Close()

	wh, _ := st.CreateWebhook(&store.Webhook{
		Name:     "DingTalk Group",
		Provider: "dingtalk",
		URL:      srv.URL + "/robot/send?access_token=abc",
		Secret:   "SEC123456",
		Events:   []string{EventBackupFailed},
		Enabled:  true,
	})
	disp := NewDispatcher(st)
	deliv, err := disp.SendTest(context.Background(), wh)
	if !sawSign {
		t.Fatal("expected DingTalk signed query params timestamp & sign")
	}
	if err == nil || deliv.Status != "fail" || !strings.Contains(deliv.Error, "310000") {
		t.Fatalf("expected DingTalk errcode failure, got err=%v deliv=%+v", err, deliv)
	}
}
