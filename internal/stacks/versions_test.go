package stacks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ypanel/internal/config"
)

func TestVersionRefreshAndDiskCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var tags []string
		switch {
		case strings.Contains(r.URL.Path, "/library/php/"):
			tags = []string{"8.5-fpm-alpine", "8.4-fpm-alpine", "8.3-fpm-alpine", "8.4-rc-fpm-alpine", "7.4-fpm-alpine", "7.2-fpm-alpine"}
		case strings.Contains(r.URL.Path, "/library/mysql/"):
			tags = []string{"26.10", "9.7", "9.6", "9.5", "9.4", "9.3", "9.2", "9.1", "9.0", "8.4", "8.0", "5.7", "5.6"}
		case strings.Contains(r.URL.Path, "/library/node/"):
			tags = []string{"24-slim", "22-slim", "20-slim", "14-slim"}
		case strings.Contains(r.URL.Path, "/library/postgres/"):
			tags = []string{"18-alpine", "17-alpine", "16-alpine", "11-alpine"}
		default:
			tags = []string{}
		}
		type item struct {
			Name string `json:"name"`
		}
		res := make([]item, len(tags))
		for i, tg := range tags {
			res[i] = item{Name: tg}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": res})
	}))
	defer srv.Close()

	cfg := &config.Config{DataDir: t.TempDir()}
	_ = cfg.EnsureDirs()
	mgr := NewManager(cfg, nil)

	cat, okCount, err := mgr.refreshVersionsFromBase(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("refreshVersionsFromBase: %v", err)
	}
	if okCount != 4 || cat.Source != "dockerhub" || cat.UpdatedAt == 0 {
		t.Fatalf("unexpected catalog: okCount=%d cat=%+v", okCount, cat)
	}
	if cat.Versions["php"][0] != "8.5" || cat.Versions["php"][1] != "8.4" {
		t.Fatalf("unexpected php versions: %v", cat.Versions["php"])
	}
	for _, v := range cat.Versions["php"] {
		if strings.Contains(v, "rc") || v == "7.2" {
			t.Fatalf("unexpected filtered php tag included: %s", v)
		}
	}
	// Classic MySQL LTS 8.0 and 5.7 must never be truncated by newer 9.x/26.x releases
	hasMySQL57, hasMySQL80 := false, false
	for _, v := range cat.Versions["mysql"] {
		if v == "5.7" {
			hasMySQL57 = true
		}
		if v == "8.0" {
			hasMySQL80 = true
		}
	}
	if !hasMySQL57 || !hasMySQL80 || cat.Versions["mysql"][0] != "26.10" {
		t.Fatalf("mysql versions missing LTS or latest: %v", cat.Versions["mysql"])
	}

	// Verify disk cache persists across a brand-new Manager instance
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "data", "image-versions-cache.json")); err != nil {
		t.Fatalf("expected disk cache file: %v", err)
	}
	mgr2 := NewManager(cfg, nil)
	loaded := mgr2.GetVersions(context.Background())
	if loaded.Source != "dockerhub" || loaded.Versions["php"][0] != "8.5" || loaded.Versions["mysql"][0] != "26.10" {
		t.Fatalf("disk cache did not reload properly: %+v", loaded)
	}
}

func TestRegistryV2BearerAuthAndFallbackRace(t *testing.T) {
	// Broken provider that returns 500
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer broken.Close()

	// Healthy Registry v2 with Bearer token exchange
	var regURL string
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "test-jwt"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-jwt" {
			w.Header().Set("Www-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="mock",scope="repo:pull"`, regURL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tags := []string{}
		switch {
		case strings.Contains(r.URL.Path, "/library/php/"):
			tags = []string{"8.6-fpm-alpine", "8.5-fpm-alpine", "7.4-fpm-alpine"}
		case strings.Contains(r.URL.Path, "/library/python/"):
			tags = []string{"3.15-slim", "3.14-slim", "3.13-slim"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tags": tags})
	}))
	defer reg.Close()
	regURL = reg.URL

	cfg := &config.Config{DataDir: t.TempDir()}
	_ = cfg.EnsureDirs()
	mgr := NewManager(cfg, nil)

	cat, okCount, err := mgr.refreshVersionsWithProviders(context.Background(), []versionProvider{
		{name: "broken", kind: "hub-api", baseURL: broken.URL},
		{name: "registry-mirror", kind: "registry-v2", baseURL: reg.URL},
	})
	if err != nil {
		t.Fatalf("refreshVersionsWithProviders: %v", err)
	}
	if okCount != 2 || cat.Source != "registry-mirror" {
		t.Fatalf("unexpected source/count: okCount=%d source=%s", okCount, cat.Source)
	}
	if cat.Versions["php"][0] != "8.6" || cat.Versions["python"][0] != "3.15" {
		t.Fatalf("unexpected fetched versions: php=%v python=%v", cat.Versions["php"], cat.Versions["python"])
	}
}

func TestOfficialImagesManifestParser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "Tags: 8.6-fpm-alpine, 8.6.0-fpm-alpine, 8.6-rc-fpm-alpine")
		fmt.Fprintln(w, "SharedTags: 8.5-fpm-alpine, 8.4-fpm-alpine")
	}))
	defer srv.Close()

	tags, err := fetchOfficialImagesManifestVersions(context.Background(), srv.Client(), srv.URL, officialRepoSpecs[0])
	if err != nil {
		t.Fatalf("fetchOfficialImagesManifestVersions: %v", err)
	}
	if len(tags) != 3 || tags[0] != "8.6" || tags[1] != "8.5" || tags[2] != "8.4" {
		t.Fatalf("unexpected manifest tags: %v", tags)
	}
}
