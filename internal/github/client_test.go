package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseOwnerRepo(t *testing.T) {
	cases := []struct {
		in    string
		owner string
		repo  string
		ok    bool
	}{
		{"https://github.com/octocat/hello-world.git", "octocat", "hello-world", true},
		{"https://github.com/octocat/Hello-World", "octocat", "Hello-World", true},
		{"git@github.com:example-org/web-app.git", "example-org", "web-app", true},
		{"https://gitee.com/user/repo.git", "", "", false},
	}
	for _, tc := range cases {
		o, r, ok := ParseOwnerRepo(tc.in)
		if ok != tc.ok || o != tc.owner || r != tc.repo {
			t.Errorf("ParseOwnerRepo(%q) = (%q,%q,%v), want (%q,%q,%v)", tc.in, o, r, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestDeviceFlowAndWebhookMock(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/device/code", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":      "dev_123",
			"user_code":        "ABCD-1234",
			"verification_uri": "https://github.com/login/device",
			"expires_in":       900,
			"interval":         5,
		})
	})
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "gho_testtoken",
			"scope":        "repo,admin:repo_hook,read:user",
		})
	})
	mux.HandleFunc("GET /repos/octocat/demo/hooks", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("POST /repos/octocat/demo/hooks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":99}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	cli := &Client{httpClient: srv.Client(), oauthBase: srv.URL, apiBase: srv.URL}

	dc, err := cli.StartDeviceFlow(context.Background(), "Ov23liTestClientID")
	if err != nil || dc.UserCode != "ABCD-1234" {
		t.Fatalf("StartDeviceFlow failed: %v, %+v", err, dc)
	}
	poll, err := cli.PollDeviceToken(context.Background(), "Ov23liTestClientID", dc.DeviceCode)
	if err != nil || poll.Status != "authorized" || poll.AccessToken != "gho_testtoken" {
		t.Fatalf("PollDeviceToken failed: %v, %+v", err, poll)
	}
	st, err := cli.CreateWebhook(context.Background(), poll.AccessToken, "octocat", "demo", "https://panel.example.com/api/webhooks/git/1", "sec123")
	if err != nil || st != "created" {
		t.Fatalf("CreateWebhook failed: status=%q err=%v", st, err)
	}
	// Reject localhost webhook
	if _, err := cli.CreateWebhook(context.Background(), poll.AccessToken, "octocat", "demo", "http://127.0.0.1:8090/api/webhooks/git/1", "sec123"); err == nil {
		t.Fatal("expected localhost webhook to be rejected")
	}
}
