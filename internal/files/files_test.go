package files

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"ypanel/internal/config"
)

func TestFileManagerSandboxAndZipSlip(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir}
	_ = cfg.EnsureDirs()
	fm := NewManager(cfg)

	// Disallow escaping outside allowed roots
	for _, bad := range []string{"../etc/passwd", "data/ypanel.db", "www/../../secret", "/etc/hosts"} {
		if _, _, err := fm.Resolve(bad); err == nil {
			t.Errorf("expected sandbox to reject path %q", bad)
		}
	}

	// Allow normal read/write/mkdir/rename/delete under www
	if _, err := fm.Mkdir("www/demo"); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}
	if _, err := fm.WriteText("www/demo/index.html", "<h1>hi</h1>"); err != nil {
		t.Fatalf("WriteText failed: %v", err)
	}
	_, content, err := fm.ReadText("www/demo/index.html")
	if err != nil || content != "<h1>hi</h1>" {
		t.Fatalf("ReadText mismatch: %q %v", content, err)
	}

	// Test ZipSlip guard: malicious ../evil.txt entry must be skipped, safe entry extracted
	zipPath := filepath.Join(dir, "www", "demo", "test.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w1, _ := zw.Create("../evil.txt")
	_, _ = w1.Write([]byte("pwned"))
	w2, _ := zw.Create("safe.txt")
	_, _ = w2.Write([]byte("ok"))
	_ = zw.Close()
	_ = zf.Close()

	cnt, err := fm.Unzip("www/demo/test.zip")
	if err != nil || cnt != 1 {
		t.Fatalf("expected 1 safe file extracted, got cnt=%d err=%v", cnt, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "www", "evil.txt")); err == nil {
		t.Fatal("ZipSlip wrote outside target dir!")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "www", "demo", "safe.txt")); err != nil || string(b) != "ok" {
		t.Fatalf("safe file not extracted properly: %v", err)
	}
}
