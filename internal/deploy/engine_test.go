package deploy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ypanel/internal/store"
)

func TestDetectFramework(t *testing.T) {
	// 1. Dockerfile
	d1 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d1, "Dockerfile"), []byte("FROM alpine"), 0o644)
	if got := DetectFramework(d1); got != "docker" {
		t.Fatalf("want docker, got %s", got)
	}

	// 2. Node static (Vue/Vite package.json with build script)
	d2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d2, "package.json"), []byte(`{"scripts":{"build":"vite build"},"dependencies":{"vue":"^3.5.0"}}`), 0o644)
	if got := DetectFramework(d2); got != "node_static" {
		t.Fatalf("want node_static, got %s", got)
	}

	// 2b. Node server (Express backend without build script)
	d2b := t.TempDir()
	_ = os.WriteFile(filepath.Join(d2b, "package.json"), []byte(`{"main":"app.js","dependencies":{"express":"^4.21.1","sharp":"^0.33.5"}}`), 0o644)
	if got := DetectFramework(d2b); got != "node_server" {
		t.Fatalf("want node_server, got %s", got)
	}
	df, startCmd := renderNodeServerDockerfile(d2b, &store.GitProject{ContainerPort: 3000})
	if startCmd != "node app.js" {
		t.Fatalf("want startCmd 'node app.js', got %q", startCmd)
	}
	if !strings.Contains(df, "FROM node:22-bookworm-slim") || !strings.Contains(df, `"node app.js"`) {
		t.Fatalf("unexpected generated Dockerfile:\n%s", df)
	}

	// 3. PHP
	d3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d3, "index.php"), []byte("<?php echo 1;"), 0o644)
	if got := DetectFramework(d3); got != "php" {
		t.Fatalf("want php, got %s", got)
	}

	// 4. Plain static
	d4 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d4, "index.html"), []byte("<h1>hi</h1>"), 0o644)
	if got := DetectFramework(d4); got != "static" {
		t.Fatalf("want static, got %s", got)
	}
}

func TestVerifyGitHubSignature(t *testing.T) {
	secret := "supersecret123"
	body := []byte(`{"ref":"refs/heads/main"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !VerifyGitHubSignature(secret, body, validSig) {
		t.Fatal("expected valid signature to pass")
	}
	if VerifyGitHubSignature(secret, body, "sha256=deadbeef") {
		t.Fatal("expected bad signature to fail")
	}
	if VerifyGitHubSignature(secret, body, "") {
		t.Fatal("expected empty signature to fail")
	}
}

func TestSwitchCurrentLinkOverExistingDir(t *testing.T) {
	base := t.TempDir()
	// Simulate placeholder real dir created by site init before first deploy
	if err := os.MkdirAll(filepath.Join(base, "current"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(base, "current", "index.html"), []byte("placeholder"), 0o644)

	rel1 := filepath.Join(base, "releases", "d1-abc")
	rel2 := filepath.Join(base, "releases", "d2-def")
	_ = os.MkdirAll(rel1, 0o755)
	_ = os.MkdirAll(rel2, 0o755)
	_ = os.WriteFile(filepath.Join(rel1, "index.html"), []byte("v1"), 0o644)
	_ = os.WriteFile(filepath.Join(rel2, "index.html"), []byte("v2"), 0o644)

	if err := switchCurrentLink(base, rel1); err != nil {
		t.Fatalf("first switchCurrentLink failed: %v", err)
	}
	if err := switchCurrentLink(base, rel2); err != nil {
		t.Fatalf("second atomic switchCurrentLink failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(base, "current", "index.html"))
	if err != nil || string(got) != "v2" {
		t.Fatalf("want v2, got %q (err=%v)", string(got), err)
	}
}
