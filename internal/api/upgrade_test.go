package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.1", "1.0.0", 1},
		{"1.10.0", "1.2.9", 1},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.0-rc1", 1},
		{"0.9.9", "1.0.0", -1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestVerifySHA256Sums(t *testing.T) {
	good := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sums := fmt.Sprintf("%s  ypanel-linux-amd64\nbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb  ypanel-linux-arm64\n", good)

	if err := verifySHA256Sums(sums, "ypanel-linux-amd64", good); err != nil {
		t.Fatalf("expected valid checksum match: %v", err)
	}
	if err := verifySHA256Sums(sums, "ypanel-linux-amd64", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"); err == nil {
		t.Fatalf("expected mismatched checksum error")
	}
	if err := verifySHA256Sums(sums, "ypanel-linux-riscv64", good); err == nil {
		t.Fatalf("expected missing entry error")
	}
}

func TestFetchLatestReleaseAndBuildUpdateCheck(t *testing.T) {
	assetName := fmt.Sprintf("ypanel-linux-%s", runtime.GOARCH)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v1.2.0",
			"body":         "## Changelog\n- Faster builds",
			"html_url":     "https://github.com/example/yipanel/releases/tag/v1.2.0",
			"published_at": "2026-12-10T08:00:00Z",
			"assets": []map[string]string{
				{"name": assetName, "browser_download_url": "https://example.com/" + assetName},
				{"name": "SHA256SUMS", "browser_download_url": "https://example.com/SHA256SUMS"},
			},
		})
	}))
	defer srv.Close()

	prevVer := AppVersion
	AppVersion = "1.0.0"
	defer func() { AppVersion = prevVer }()

	rel, code, err := fetchLatestReleaseFromBase(context.Background(), srv.URL, "example/yipanel", "")
	if err != nil || code != 200 {
		t.Fatalf("fetchLatestReleaseFromBase: code=%d err=%v", code, err)
	}
	info := buildUpdateCheckResult(rel, "example/yipanel")
	if !info.HasUpdate || info.LatestVersion != "1.2.0" || info.AssetURL == "" || info.ChecksumsURL == "" {
		t.Fatalf("unexpected update check result: %+v", info)
	}
}
