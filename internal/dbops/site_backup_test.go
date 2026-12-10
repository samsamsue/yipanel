package dbops

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ypanel/internal/config"
)

func readTarEntries(t *testing.T, archivePath string) (map[string]string, *incrementalMeta) {
	t.Helper()
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	entries := map[string]string{}
	var meta *incrementalMeta
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		b, _ := io.ReadAll(tr)
		if hdr.Name == ".ypanel-incremental-meta.json" {
			var m incrementalMeta
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("unmarshal meta: %v", err)
			}
			meta = &m
		} else {
			entries[hdr.Name] = string(b)
		}
	}
	return entries, meta
}

func TestDirectoryIncrementalBackupLifecycle(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{DataDir: filepath.Join(tmp, "ypanel-data")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	mgr := NewManager(cfg, nil)
	ctx := context.Background()

	// Create an arbitrary absolute target directory outside www/
	srcDir := filepath.Join(tmp, "my-app")
	_ = os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755)
	_ = os.MkdirAll(filepath.Join(srcDir, "node_modules", "pkg"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "index.txt"), []byte("v1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "sub", "keep.txt"), []byte("keep"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "remove-me.txt"), []byte("bye"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "debug.log"), []byte("ignore-log"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "node_modules", "pkg", "a.js"), []byte("ignore-nm"), 0o644)

	excludes := "node_modules, *.log"

	// 1. First incremental run -> automatically creates full baseline
	r1, err := mgr.BackupDirectoryWithOptions(ctx, 42, srcDir, BackupModeIncremental, excludes, 3)
	if err != nil {
		t.Fatalf("run1: %v", err)
	}
	if r1.Skipped || r1.Mode != BackupModeFull || r1.TotalFiles != 3 {
		t.Fatalf("unexpected run1 result: %+v", r1)
	}
	abs1, _ := mgr.ResolveBackupPath(r1.Backup.File)
	entries1, meta1 := readTarEntries(t, abs1)
	if meta1 != nil {
		t.Fatal("full baseline should not contain incremental meta")
	}
	if len(entries1) != 3 {
		t.Fatalf("expected 3 packed files (excluding node_modules & *.log), got %v", entries1)
	}

	// 2. Second run with NO changes -> skipped!
	r2, err := mgr.BackupDirectoryWithOptions(ctx, 42, srcDir, BackupModeIncremental, excludes, 3)
	if err != nil {
		t.Fatalf("run2: %v", err)
	}
	if !r2.Skipped || r2.Backup != nil {
		t.Fatalf("expected run2 to skip with 0 changes, got %+v", r2)
	}

	// 3. Modify 1 file, add 1 file, delete 1 file -> incremental archive!
	time.Sleep(1100 * time.Millisecond) // ensure distinct timestamp filename
	_ = os.WriteFile(filepath.Join(srcDir, "index.txt"), []byte("v2-updated"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "new.txt"), []byte("hello"), 0o644)
	_ = os.Remove(filepath.Join(srcDir, "remove-me.txt"))

	r3, err := mgr.BackupDirectoryWithOptions(ctx, 42, srcDir, BackupModeIncremental, excludes, 3)
	if err != nil {
		t.Fatalf("run3: %v", err)
	}
	if r3.Skipped || r3.Mode != BackupModeIncremental {
		t.Fatalf("expected incremental run3, got %+v", r3)
	}
	if r3.AddedCount != 1 || r3.ModifiedCnt != 1 || r3.DeletedCount != 1 {
		t.Fatalf("expected 1/1/1 diff, got %+v", r3)
	}
	abs3, _ := mgr.ResolveBackupPath(r3.Backup.File)
	entries3, meta3 := readTarEntries(t, abs3)
	if len(entries3) != 2 || entries3["my-app/index.txt"] != "v2-updated" || entries3["my-app/new.txt"] != "hello" {
		t.Fatalf("unexpected incremental entries: %v", entries3)
	}
	if meta3 == nil || meta3.BaseArchive != r1.Backup.Name || len(meta3.Deleted) != 1 || meta3.Deleted[0] != "remove-me.txt" {
		t.Fatalf("unexpected incremental meta: %+v", meta3)
	}
	if _, ok := entries3["my-app/sub/keep.txt"]; ok {
		t.Fatal("unchanged file sub/keep.txt should NOT be packed into incremental archive")
	}

	// 4. Another incremental -> reaches keepCount=3 -> next run rotates cleanly into a new full baseline!
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(srcDir, "inc2.txt"), []byte("inc2"), 0o644)
	r4, err := mgr.BackupDirectoryWithOptions(ctx, 42, srcDir, BackupModeIncremental, excludes, 3)
	if err != nil || r4.Mode != BackupModeIncremental {
		t.Fatalf("expected incremental run4, got %+v err=%v", r4, err)
	}
	// Verify baseline full archive is still protected on disk
	if _, err := os.Stat(abs1); err != nil {
		t.Fatalf("baseline full archive must remain protected while chain active: %v", err)
	}

	// 5. Next run (chain len == 3 == keepCount) rotates to fresh full baseline!
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(srcDir, "inc3.txt"), []byte("inc3"), 0o644)
	r5, err := mgr.BackupDirectoryWithOptions(ctx, 42, srcDir, BackupModeIncremental, excludes, 3)
	if err != nil || r5.Mode != BackupModeFull || !strings.Contains(r5.Backup.Name, "-full-") {
		t.Fatalf("expected automatic baseline rotation to full on run5, got %+v err=%v", r5, err)
	}
}

func TestSnapshotChainInspectAndPointInTimeRestore(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{DataDir: filepath.Join(tmp, "ypanel-data")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	mgr := NewManager(cfg, nil)
	ctx := context.Background()

	srcDir := filepath.Join(tmp, "site-src")
	_ = os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("a-v1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "b.txt"), []byte("b-v1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "sub", "c.txt"), []byte("c-v1"), 0o644)

	// Snapshot 0: full baseline
	r0, err := mgr.BackupDirectoryWithOptions(ctx, 7, srcDir, BackupModeIncremental, "", 5)
	if err != nil {
		t.Fatalf("r0: %v", err)
	}

	// Snapshot 1: modify a.txt, delete b.txt, add d.txt
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("a-v2"), 0o644)
	_ = os.Remove(filepath.Join(srcDir, "b.txt"))
	_ = os.WriteFile(filepath.Join(srcDir, "d.txt"), []byte("d-v1"), 0o644)
	r1, err := mgr.BackupDirectoryWithOptions(ctx, 7, srcDir, BackupModeIncremental, "", 5)
	if err != nil {
		t.Fatalf("r1: %v", err)
	}

	// Snapshot 2: add e.txt
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(srcDir, "e.txt"), []byte("e-v1"), 0o644)
	r2, err := mgr.BackupDirectoryWithOptions(ctx, 7, srcDir, BackupModeIncremental, "", 5)
	if err != nil {
		t.Fatalf("r2: %v", err)
	}

	// 1. Verify ListSnapshotChains
	chains := mgr.ListSnapshotChains()
	if len(chains) != 1 || len(chains[0].ActiveChain) != 3 {
		t.Fatalf("expected 1 chain with 3 nodes, got %+v", chains)
	}
	chainID := chains[0].ID
	if ok, _ := mgr.IsArchiveInActiveChain(r0.Backup.File); !ok {
		t.Fatal("expected base archive to be protected in active chain")
	}

	// 2. Inspect inc1 diff
	insp, err := mgr.InspectLocalArchive(r1.Backup.File)
	if err != nil || insp.Mode != BackupModeIncremental || len(insp.Added) != 1 || len(insp.Modified) != 1 || len(insp.Deleted) != 1 {
		t.Fatalf("unexpected inc1 inspection: %+v err=%v", insp, err)
	}

	// 3. Point-in-time restore to inc1 (should NOT contain e.txt, SHOULD have deleted b.txt and updated a.txt)
	restore1Dir := filepath.Join(tmp, "restore-t1")
	rep1, err := mgr.RestoreSnapshot(ctx, chainID, r1.Backup.Name, restore1Dir, true, nil)
	if err != nil {
		t.Fatalf("RestoreSnapshot t1: %v", err)
	}
	if len(rep1.ArchivesUsed) != 2 || rep1.FilesDeleted != 1 {
		t.Fatalf("unexpected restore1 report: %+v", rep1)
	}
	if got, _ := os.ReadFile(filepath.Join(restore1Dir, "a.txt")); string(got) != "a-v2" {
		t.Fatalf("a.txt = %q, want a-v2", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(restore1Dir, "d.txt")); string(got) != "d-v1" {
		t.Fatalf("d.txt = %q, want d-v1", string(got))
	}
	if _, err := os.Stat(filepath.Join(restore1Dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected b.txt to be deleted on t1 restore")
	}
	if _, err := os.Stat(filepath.Join(restore1Dir, "e.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected e.txt NOT to exist on t1 restore")
	}

	// 4. Remote-fallback restore to inc2 after removing local files
	remoteCopies := map[string][]byte{}
	for _, bf := range []*BackupFile{r0.Backup, r1.Backup, r2.Backup} {
		abs, _ := mgr.ResolveBackupPath(bf.File)
		data, _ := os.ReadFile(abs)
		remoteCopies[bf.File] = data
		_ = os.Remove(abs)
	}
	restore2Dir := filepath.Join(tmp, "restore-t2-remote")
	rep2, err := mgr.RestoreSnapshot(ctx, chainID, r2.Backup.Name, restore2Dir, true, func(ctx context.Context, relKey string) (io.ReadCloser, error) {
		b, ok := remoteCopies[relKey]
		if !ok {
			return nil, os.ErrNotExist
		}
		return io.NopCloser(strings.NewReader(string(b))), nil
	})
	if err != nil {
		t.Fatalf("RestoreSnapshot remote t2: %v", err)
	}
	if len(rep2.ArchivesUsed) != 3 {
		t.Fatalf("expected 3 archives replayed from remote, got %+v", rep2)
	}
	if got, _ := os.ReadFile(filepath.Join(restore2Dir, "e.txt")); string(got) != "e-v1" {
		t.Fatalf("e.txt = %q, want e-v1", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(restore2Dir, "sub", "c.txt")); string(got) != "c-v1" {
		t.Fatalf("sub/c.txt = %q, want c-v1", string(got))
	}
}

func TestPreviewDryRunAndSingleFileExtract(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{DataDir: filepath.Join(tmp, "ypanel-data")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	mgr := NewManager(cfg, nil)
	ctx := context.Background()

	srcDir := filepath.Join(tmp, "demo-proj")
	_ = os.MkdirAll(filepath.Join(srcDir, "src"), 0o755)
	_ = os.MkdirAll(filepath.Join(srcDir, "cache"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "index.php"), []byte("<?php echo 1;"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "src", "settings.json"), []byte(`{"env":"prod"}`), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "cache", "tmp.bin"), []byte("0123456789abcdef"), 0o644)

	// 1. Pre-scan preview with exclude "cache"
	prev, err := mgr.PreviewDirectoryBackup(ctx, srcDir, "cache")
	if err != nil {
		t.Fatalf("PreviewDirectoryBackup: %v", err)
	}
	if prev.TotalFiles != 2 || prev.ExcludedFiles != 1 || prev.ExcludedBytes != 16 {
		t.Fatalf("unexpected preview stats: %+v", prev)
	}
	if len(prev.TopDirs) == 0 || len(prev.TopExts) == 0 || len(prev.LargestFiles) != 2 {
		t.Fatalf("expected top dirs/exts/largest populated: %+v", prev)
	}

	// 2. Run initial baseline backup, then inspect rich stats & extract single file
	r0, err := mgr.BackupDirectoryWithOptions(ctx, 9, srcDir, BackupModeIncremental, "cache", 5)
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	insp, err := mgr.InspectLocalArchive(r0.Backup.File)
	if err != nil {
		t.Fatalf("InspectLocalArchive: %v", err)
	}
	if insp.TotalEntries != 2 || insp.UncompressedBytes <= 0 || insp.CompressedBytes <= 0 || len(insp.TopDirs) == 0 || len(insp.Entries) != 2 {
		t.Fatalf("unexpected rich inspection: %+v", insp)
	}

	abs0, _ := mgr.ResolveBackupPath(r0.Backup.File)
	f, _ := os.Open(abs0)
	defer f.Close()
	var buf strings.Builder
	if _, err := mgr.ExtractSingleFileFromArchive(f, "src/settings.json", &buf); err != nil {
		t.Fatalf("ExtractSingleFileFromArchive: %v", err)
	}
	if buf.String() != `{"env":"prod"}` {
		t.Fatalf("extracted = %q, want config.json contents", buf.String())
	}

	// 3. Modify & add files, then Dry-Run pending changes without creating archive
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(srcDir, "src", "settings.json"), []byte(`{"env":"staging-updated"}`), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "added.md"), []byte("# new"), 0o644)
	_ = os.Remove(filepath.Join(srcDir, "index.php"))

	chains := mgr.ListSnapshotChains()
	dry, err := mgr.PreviewChainPendingChanges(ctx, chains[0].ID)
	if err != nil {
		t.Fatalf("PreviewChainPendingChanges: %v", err)
	}
	if dry.AddedCount != 1 || dry.ModifiedCount != 1 || dry.DeletedCount != 1 || dry.EstimatedBytes != int64(len(`{"env":"staging-updated"}`)+len("# new")) {
		t.Fatalf("unexpected dry-run report: %+v", dry)
	}
}

func TestRollbackToEarlierNodeRemovesNewerFilesAndKeepsExcluded(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{DataDir: filepath.Join(tmp, "ypanel-data")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	mgr := NewManager(cfg, nil)
	ctx := context.Background()

	srcDir := filepath.Join(tmp, "files")
	_ = os.MkdirAll(filepath.Join(srcDir, "cache"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("only-in-full"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "cache", "keep.log"), []byte("excluded-file"), 0o644)

	// Node 0: base full (1 file: a.txt)
	r0, err := mgr.BackupDirectoryWithOptions(ctx, 11, srcDir, BackupModeIncremental, "cache", 5)
	if err != nil {
		t.Fatalf("r0: %v", err)
	}

	// Node 1: add b.txt and sub/extra.txt, modify a.txt
	time.Sleep(1100 * time.Millisecond)
	_ = os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("modified-in-inc1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "b.txt"), []byte("added-in-inc1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "sub", "extra.txt"), []byte("nested-extra"), 0o644)
	if _, err := mgr.BackupDirectoryWithOptions(ctx, 11, srcDir, BackupModeIncremental, "cache", 5); err != nil {
		t.Fatalf("r1: %v", err)
	}

	chains := mgr.ListSnapshotChains()
	chainID := chains[0].ID

	// In-place strict rollback to Node 0 (full baseline)
	rep, err := mgr.RestoreSnapshotWithOpts(ctx, chainID, r0.Backup.Name, srcDir, true, true, nil)
	if err != nil {
		t.Fatalf("rollback to full: %v", err)
	}
	if rep.FilesDeleted != 2 {
		t.Fatalf("expected 2 newer files deleted (b.txt & sub/extra.txt), got %+v", rep)
	}
	if got, _ := os.ReadFile(filepath.Join(srcDir, "a.txt")); string(got) != "only-in-full" {
		t.Fatalf("a.txt = %q, want only-in-full", string(got))
	}
	if _, err := os.Stat(filepath.Join(srcDir, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("expected b.txt to be removed on rollback to base full")
	}
	if _, err := os.Stat(filepath.Join(srcDir, "sub")); !os.IsNotExist(err) {
		t.Fatal("expected empty leftover dir sub/ to be removed")
	}
	// Excluded file MUST remain untouched!
	if got, err := os.ReadFile(filepath.Join(srcDir, "cache", "keep.log")); err != nil || string(got) != "excluded-file" {
		t.Fatalf("expected excluded cache/keep.log to be preserved, got %q err=%v", string(got), err)
	}
}
