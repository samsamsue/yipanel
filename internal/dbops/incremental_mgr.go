package dbops

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SnapshotRecord stores per-snapshot metadata inside a directory backup manifest.
type SnapshotRecord struct {
	Archive       string `json:"archive"`        // filename, e.g. app-inc-20261210-120000.tar.gz
	File          string `json:"file"`           // relative backup file path: dirs/<slug>/<archive>
	Mode          string `json:"mode"`           // full | incremental
	BaseArchive   string `json:"base_archive"`   // full archive this snapshot belongs to
	Size          int64  `json:"size"`           // archive bytes
	CreatedAt     int64  `json:"created_at"`     // unix seconds
	TotalFiles    int    `json:"total_files"`    // monitored total files at snapshot time
	AddedCount    int    `json:"added_count"`
	ModifiedCount int    `json:"modified_count"`
	DeletedCount  int    `json:"deleted_count"`
	StorageID     int64  `json:"storage_id,omitempty"`
	LocalExists   bool   `json:"local_exists"`
	IsBase        bool   `json:"is_base,omitempty"`
	IsActive      bool   `json:"is_active,omitempty"`
}

// SnapshotChain represents one managed directory's incremental backup state and history.
type SnapshotChain struct {
	ID              string           `json:"id"` // manifest key, e.g. job-1-app
	JobID           int64            `json:"job_id"`
	Slug            string           `json:"slug"`
	TargetPath      string           `json:"target_path"`
	BaseArchive     string           `json:"base_archive"`
	LastArchive     string           `json:"last_archive"`
	StorageID       int64            `json:"storage_id"`
	ExcludePatterns string           `json:"exclude_patterns"`
	KeepCount       int              `json:"keep_count"`
	TotalFiles      int              `json:"total_files"`
	UpdatedAt       int64            `json:"updated_at"`
	ActiveChain     []SnapshotRecord `json:"active_chain"`
	OlderSnapshots  []SnapshotRecord `json:"older_snapshots"`
	LocalBytes      int64            `json:"local_bytes"`
}

// ArchiveInspection describes the contents or incremental diff of one archive.
type ArchiveInspection struct {
	Archive           string             `json:"archive"`
	Mode              string             `json:"mode"` // full | incremental
	SourceDir         string             `json:"source_dir,omitempty"`
	BaseArchive       string             `json:"base_archive,omitempty"`
	ParentArchive     string             `json:"parent_archive,omitempty"`
	CreatedAt         string             `json:"created_at,omitempty"`
	Added             []string           `json:"added,omitempty"`
	Modified          []string           `json:"modified,omitempty"`
	Deleted           []string           `json:"deleted,omitempty"`
	Files             []string           `json:"files,omitempty"`
	Entries           []ArchiveFileEntry `json:"entries,omitempty"`
	TotalEntries      int                `json:"total_entries"`
	UncompressedBytes int64              `json:"uncompressed_bytes"`
	CompressedBytes   int64              `json:"compressed_bytes,omitempty"`
	TopDirs           []GroupStat        `json:"top_dirs,omitempty"`
	TopExts           []GroupStat        `json:"top_exts,omitempty"`
	Truncated         bool               `json:"truncated,omitempty"`
}

// RestoreReport summarizes a completed point-in-time directory restore.
type RestoreReport struct {
	DestDir      string   `json:"dest_dir"`
	ArchivesUsed []string `json:"archives_used"`
	FilesWritten int      `json:"files_written"`
	FilesDeleted int      `json:"files_deleted"`
}

func (m *Manager) manifestDir() string {
	return filepath.Join(m.cfg.DataDir, "data", "backup-manifests")
}

func (m *Manager) loadManifestByID(id string) (*dirBackupManifest, string, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "\\") || strings.Contains(id, "..") {
		return nil, "", errors.New("无效快照链 ID")
	}
	p := filepath.Join(m.manifestDir(), id+".json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, p, fmt.Errorf("未找到快照链 %s", id)
	}
	var mf dirBackupManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, p, fmt.Errorf("解析快照清单失败: %w", err)
	}
	return &mf, p, nil
}

// RecordSnapshotStorage marks the storage_id on the latest snapshot record inside a manifest
// after a cron or manual remote upload succeeds.
func (m *Manager) RecordSnapshotStorage(jobID int64, slug, archiveName string, storageID int64) {
	id := slug
	if jobID > 0 {
		id = fmt.Sprintf("job-%d-%s", jobID, slug)
	}
	mf, p, err := m.loadManifestByID(id)
	if err != nil {
		return
	}
	mf.StorageID = storageID
	for i := range mf.History {
		if mf.History[i].Archive == archiveName {
			mf.History[i].StorageID = storageID
		}
	}
	if b, err := json.Marshal(mf); err == nil {
		_ = os.WriteFile(p, b, 0o600)
	}
}

// ListSnapshotChains returns all directory backup snapshot chains discovered from manifests.
func (m *Manager) ListSnapshotChains() []SnapshotChain {
	entries, err := os.ReadDir(m.manifestDir())
	if err != nil {
		return []SnapshotChain{}
	}
	out := make([]SnapshotChain, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		mf, _, err := m.loadManifestByID(id)
		if err != nil {
			continue
		}
		chain := m.buildSnapshotChainView(id, mf)
		out = append(out, chain)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

// GetSnapshotChain returns a single chain by manifest ID.
func (m *Manager) GetSnapshotChain(id string) (*SnapshotChain, error) {
	mf, _, err := m.loadManifestByID(id)
	if err != nil {
		return nil, err
	}
	ch := m.buildSnapshotChainView(id, mf)
	return &ch, nil
}

func (m *Manager) buildSnapshotChainView(id string, mf *dirBackupManifest) SnapshotChain {
	slug := mf.Slug
	if slug == "" {
		slug = strings.Trim(dirSlugRe.ReplaceAllString(filepath.Base(mf.TargetPath), "-"), "-._")
		if slug == "" {
			slug = "dir"
		}
	}
	bDir := filepath.Join(m.cfg.BackupsDir(), "dirs", slug)
	diskInfo := map[string]os.FileInfo{}
	if dirEntries, err := os.ReadDir(bDir); err == nil {
		for _, de := range dirEntries {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".tar.gz") {
				continue
			}
			if info, err := de.Info(); err == nil {
				diskInfo[de.Name()] = info
			}
		}
	}

	histByName := map[string]SnapshotRecord{}
	for _, rec := range mf.History {
		histByName[rec.Archive] = rec
	}

	activeSet := map[string]bool{}
	active := make([]SnapshotRecord, 0, len(mf.ChainFiles))
	var localBytes int64
	seenLocal := map[string]bool{}

	for idx, fn := range mf.ChainFiles {
		activeSet[fn] = true
		rec, ok := histByName[fn]
		if !ok {
			mode := BackupModeIncremental
			if idx == 0 || strings.Contains(fn, "-full-") {
				mode = BackupModeFull
			}
			rec = SnapshotRecord{
				Archive:     fn,
				File:        "dirs/" + slug + "/" + fn,
				Mode:        mode,
				BaseArchive: mf.BaseArchive,
				StorageID:   mf.StorageID,
			}
		}
		if fi, exists := diskInfo[fn]; exists {
			rec.LocalExists = true
			rec.Size = fi.Size()
			if rec.CreatedAt == 0 {
				rec.CreatedAt = fi.ModTime().Unix()
			}
			if !seenLocal[fn] {
				localBytes += fi.Size()
				seenLocal[fn] = true
			}
		} else {
			rec.LocalExists = false
		}
		if rec.StorageID == 0 {
			rec.StorageID = mf.StorageID
		}
		rec.IsBase = idx == 0 || fn == mf.BaseArchive
		rec.IsActive = true
		active = append(active, rec)
	}

	// Collect older (rotated) snapshots from history & disk
	olderMap := map[string]SnapshotRecord{}
	for _, rec := range mf.History {
		if activeSet[rec.Archive] {
			continue
		}
		if fi, exists := diskInfo[rec.Archive]; exists {
			rec.LocalExists = true
			rec.Size = fi.Size()
			if !seenLocal[rec.Archive] {
				localBytes += fi.Size()
				seenLocal[rec.Archive] = true
			}
		} else if rec.StorageID == 0 {
			// Neither local nor remote -> skip ghost record
			continue
		}
		rec.IsActive = false
		olderMap[rec.Archive] = rec
	}
	for fn, fi := range diskInfo {
		if activeSet[fn] {
			continue
		}
		if _, ok := olderMap[fn]; ok {
			continue
		}
		mode := BackupModeFull
		if strings.Contains(fn, "-inc-") {
			mode = BackupModeIncremental
		}
		if !seenLocal[fn] {
			localBytes += fi.Size()
			seenLocal[fn] = true
		}
		olderMap[fn] = SnapshotRecord{
			Archive:     fn,
			File:        "dirs/" + slug + "/" + fn,
			Mode:        mode,
			Size:        fi.Size(),
			CreatedAt:   fi.ModTime().Unix(),
			LocalExists: true,
			IsActive:    false,
		}
	}
	older := make([]SnapshotRecord, 0, len(olderMap))
	for _, r := range olderMap {
		older = append(older, r)
	}
	sort.Slice(older, func(i, j int) bool {
		if older[i].CreatedAt != older[j].CreatedAt {
			return older[i].CreatedAt > older[j].CreatedAt
		}
		return older[i].Archive > older[j].Archive
	})

	return SnapshotChain{
		ID:              id,
		JobID:           mf.JobID,
		Slug:            slug,
		TargetPath:      mf.TargetPath,
		BaseArchive:     mf.BaseArchive,
		LastArchive:     mf.LastArchive,
		StorageID:       mf.StorageID,
		ExcludePatterns: mf.ExcludePatterns,
		KeepCount:       mf.KeepCount,
		TotalFiles:      len(mf.Files),
		UpdatedAt:       mf.UpdatedAt,
		ActiveChain:     active,
		OlderSnapshots:  older,
		LocalBytes:      localBytes,
	}
}

// InspectArchiveStream inspects a .tar.gz directory archive (local or remote stream) and returns its rich diff/stats.
func (m *Manager) InspectArchiveStream(archiveName string, r io.Reader) (*ArchiveInspection, error) {
	return m.InspectArchiveStreamRich(archiveName, 0, r)
}

// InspectLocalArchive inspects a local backup file under BackupsDir.
func (m *Manager) InspectLocalArchive(relFile string) (*ArchiveInspection, error) {
	abs, err := m.ResolveBackupPath(relFile)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var sz int64
	if st, err := f.Stat(); err == nil {
		sz = st.Size()
	}
	return m.InspectArchiveStreamRich(filepath.Base(abs), sz, f)
}

// ResolveReplaySequence computes the ordered list of archives required to restore targetArchive.
func (m *Manager) ResolveReplaySequence(chainID, targetArchive string) (*SnapshotChain, []SnapshotRecord, error) {
	chain, err := m.GetSnapshotChain(chainID)
	if err != nil {
		return nil, nil, err
	}
	targetArchive = strings.TrimSpace(targetArchive)
	if targetArchive == "" {
		return nil, nil, errors.New("请指定要恢复的快照归档")
	}

	// 1. Check active chain first
	for idx, rec := range chain.ActiveChain {
		if rec.Archive == targetArchive {
			if rec.Mode == BackupModeFull {
				return chain, []SnapshotRecord{rec}, nil
			}
			return chain, append([]SnapshotRecord(nil), chain.ActiveChain[:idx+1]...), nil
		}
	}

	// 2. Check older snapshots: find target and if incremental, collect its base + preceding incrementals with same BaseArchive
	var targetRec *SnapshotRecord
	for i := range chain.OlderSnapshots {
		if chain.OlderSnapshots[i].Archive == targetArchive {
			cp := chain.OlderSnapshots[i]
			targetRec = &cp
			break
		}
	}
	if targetRec == nil {
		return nil, nil, fmt.Errorf("快照归档 %s 不属于当前目录链", targetArchive)
	}
	if targetRec.Mode == BackupModeFull {
		return chain, []SnapshotRecord{*targetRec}, nil
	}
	base := targetRec.BaseArchive
	if base == "" {
		// Try reading metadata from local archive to locate its base_archive
		if targetRec.LocalExists {
			if insp, iErr := m.InspectLocalArchive(targetRec.File); iErr == nil && insp.BaseArchive != "" {
				base = insp.BaseArchive
			}
		}
	}
	if base == "" {
		return nil, nil, fmt.Errorf("无法定位增量快照 %s 对应的基线全量包", targetArchive)
	}

	var seq []SnapshotRecord
	var baseRec *SnapshotRecord
	for _, r := range chain.OlderSnapshots {
		if r.Archive == base {
			cp := r
			baseRec = &cp
		} else if r.BaseArchive == base && r.Archive <= targetRec.Archive {
			seq = append(seq, r)
		}
	}
	if baseRec == nil {
		return nil, nil, fmt.Errorf("历史基线全量包 %s 已不存在，无法恢复此历史增量点", base)
	}
	sort.Slice(seq, func(i, j int) bool { return seq[i].Archive < seq[j].Archive })
	return chain, append([]SnapshotRecord{*baseRec}, seq...), nil
}

// RestoreSnapshot replays [base_full -> inc1 -> ... -> targetArchive] into destDir (or chain.TargetPath if empty).
// remoteFetcher is called lazily only when a required archive is not present on local disk.
// RestoreSnapshot replays [base_full -> inc1 -> ... -> targetArchive] into destDir (or chain.TargetPath if empty).
// When applyDeletes is true, it replays incremental deletion records AND prunes any extra files in destDir
// that did not exist at the target snapshot point (while strictly preserving paths matching chain.ExcludePatterns).
func (m *Manager) RestoreSnapshot(
	ctx context.Context,
	chainID, targetArchive, destDir string,
	applyDeletes bool,
	remoteFetcher func(ctx context.Context, relKey string) (io.ReadCloser, error),
) (*RestoreReport, error) {
	return m.RestoreSnapshotWithOpts(ctx, chainID, targetArchive, destDir, applyDeletes, applyDeletes, remoteFetcher)
}

func (m *Manager) RestoreSnapshotWithOpts(
	ctx context.Context,
	chainID, targetArchive, destDir string,
	applyDeletes bool,
	cleanExtra bool,
	remoteFetcher func(ctx context.Context, relKey string) (io.ReadCloser, error),
) (*RestoreReport, error) {
	chain, seq, err := m.ResolveReplaySequence(chainID, targetArchive)
	if err != nil {
		return nil, err
	}
	if len(seq) == 0 {
		return nil, errors.New("未找到可回放的归档序列")
	}

	dest := strings.TrimSpace(destDir)
	if dest == "" {
		dest = chain.TargetPath
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return nil, fmt.Errorf("目标恢复路径无效: %w", err)
	}
	if destAbs == "/" || destAbs == filepath.VolumeName(destAbs)+string(os.PathSeparator) {
		return nil, errors.New("出于安全保护，禁止恢复到系统根目录 /")
	}

	// Pre-flight verify all archives in sequence are reachable (local or remote fetcher present)
	for _, step := range seq {
		if !step.LocalExists && remoteFetcher == nil {
			return nil, fmt.Errorf("缺少本地归档 %s 且未关联可用远程存储，无法完成链式恢复", step.Archive)
		}
	}

	if err := os.MkdirAll(destAbs, 0o755); err != nil {
		return nil, fmt.Errorf("创建恢复目标目录失败: %w", err)
	}

	report := &RestoreReport{
		DestDir:      destAbs,
		ArchivesUsed: make([]string, 0, len(seq)),
	}
	expectedFiles := make(map[string]bool)

	for _, step := range seq {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var rc io.ReadCloser
		if step.LocalExists {
			abs, err := m.ResolveBackupPath(step.File)
			if err != nil {
				return nil, err
			}
			rc, err = os.Open(abs)
			if err != nil {
				return nil, fmt.Errorf("打开本地归档 %s 失败: %w", step.Archive, err)
			}
		} else {
			var fErr error
			rc, fErr = remoteFetcher(ctx, step.File)
			if fErr != nil {
				return nil, fmt.Errorf("从远程存储拉取归档 %s 失败: %w", step.Archive, fErr)
			}
		}

		written, deleted, applyErr := applyArchiveToDir(ctx, rc, destAbs, chain.Slug, applyDeletes, expectedFiles)
		_ = rc.Close()
		if applyErr != nil {
			return nil, fmt.Errorf("回放归档 %s 失败: %w", step.Archive, applyErr)
		}
		report.ArchivesUsed = append(report.ArchivesUsed, step.Archive)
		report.FilesWritten += written
		report.FilesDeleted += deleted
	}

	// Exact point-in-time mirror cleanup: remove files in destAbs that did not exist at the target snapshot,
	// while strictly skipping BackupsDir and any paths matched by chain.ExcludePatterns.
	if cleanExtra {
		excludes := parseExcludePatterns(chain.ExcludePatterns)
		backupsAbs, _ := filepath.Abs(m.cfg.BackupsDir())
		var dirsToCheck []string
		_ = filepath.Walk(destAbs, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil || ctx.Err() != nil {
				return nil
			}
			absP, _ := filepath.Abs(p)
			if absP == backupsAbs || strings.HasPrefix(absP, backupsAbs+string(os.PathSeparator)) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(destAbs, p)
			if err != nil || rel == "." {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if matchesExclude(relSlash, info.Name(), excludes) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if info.IsDir() {
				dirsToCheck = append(dirsToCheck, absP)
				return nil
			}
			if !expectedFiles[relSlash] {
				if err := os.Remove(absP); err == nil {
					report.FilesDeleted++
				}
			}
			return nil
		})
		// Remove any leftover empty subdirectories deepest-first
		sort.Slice(dirsToCheck, func(i, j int) bool { return len(dirsToCheck[i]) > len(dirsToCheck[j]) })
		for _, d := range dirsToCheck {
			if ents, err := os.ReadDir(d); err == nil && len(ents) == 0 {
				_ = os.Remove(d)
			}
		}
	}

	return report, nil
}

func applyArchiveToDir(ctx context.Context, r io.Reader, destAbs, slug string, applyDeletes bool, expectedFiles map[string]bool) (int, int, error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return 0, 0, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	written := 0
	var deletedList []string
	prefix := slug + "/"

	for {
		if ctx.Err() != nil {
			return written, 0, ctx.Err()
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return written, 0, err
		}
		if hdr.Name == ".ypanel-incremental-meta.json" {
			data, _ := io.ReadAll(io.LimitReader(tr, 4<<20))
			var meta incrementalMeta
			if json.Unmarshal(data, &meta) == nil {
				deletedList = meta.Deleted
			}
			continue
		}

		rel := strings.TrimPrefix(filepath.ToSlash(hdr.Name), prefix)
		rel = strings.TrimLeft(rel, "/")
		if rel == "" || rel == "." {
			continue
		}
		cleanRel := filepath.Clean(filepath.FromSlash(rel))
		if cleanRel == "." || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			continue
		}
		target := filepath.Join(destAbs, cleanRel)
		absTarget, err := filepath.Abs(target)
		if err != nil || (absTarget != destAbs && !strings.HasPrefix(absTarget, destAbs+string(os.PathSeparator))) {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			_ = os.MkdirAll(absTarget, 0o755)
		case tar.TypeSymlink:
			_ = os.MkdirAll(filepath.Dir(absTarget), 0o755)
			_ = os.Remove(absTarget)
			_ = os.Symlink(hdr.Linkname, absTarget)
			if expectedFiles != nil {
				expectedFiles[filepath.ToSlash(cleanRel)] = true
			}
			written++
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(absTarget), 0o755); err != nil {
				return written, 0, err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			outF, err := os.OpenFile(absTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return written, 0, err
			}
			if _, err := io.Copy(outF, tr); err != nil {
				_ = outF.Close()
				return written, 0, err
			}
			_ = outF.Close()
			if !hdr.ModTime.IsZero() {
				_ = os.Chtimes(absTarget, hdr.ModTime, hdr.ModTime)
			}
			if expectedFiles != nil {
				expectedFiles[filepath.ToSlash(cleanRel)] = true
			}
			written++
		}
	}

	deleted := 0
	if applyDeletes {
		for _, dRel := range deletedList {
			cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimLeft(dRel, "/")))
			if cleanRel == "." || cleanRel == "" || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
				continue
			}
			target := filepath.Join(destAbs, cleanRel)
			absTarget, err := filepath.Abs(target)
			if err != nil || absTarget == destAbs || !strings.HasPrefix(absTarget, destAbs+string(os.PathSeparator)) {
				continue
			}
			if expectedFiles != nil {
				delete(expectedFiles, filepath.ToSlash(cleanRel))
			}
			if err := os.Remove(absTarget); err == nil {
				deleted++
			}
		}
	}
	return written, deleted, nil
}

// ResetSnapshotChain resets a chain's manifest so the next backup creates a brand-new full baseline.
func (m *Manager) ResetSnapshotChain(chainID string) error {
	mf, p, err := m.loadManifestByID(chainID)
	if err != nil {
		return err
	}
	mf.BaseArchive = ""
	mf.LastArchive = ""
	mf.ChainFiles = nil
	mf.Files = map[string]manifestFileEntry{}
	mf.UpdatedAt = time.Now().Unix()
	b, err := json.Marshal(mf)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

// DeleteSnapshotChain removes a manifest file and optionally deletes its local archive directory.
func (m *Manager) DeleteSnapshotChain(chainID string, purgeLocal bool) error {
	mf, p, err := m.loadManifestByID(chainID)
	if err != nil {
		return err
	}
	if purgeLocal && mf.Slug != "" {
		bDir := filepath.Join(m.cfg.BackupsDir(), "dirs", mf.Slug)
		_ = os.RemoveAll(bDir)
	}
	return os.Remove(p)
}

// IsArchiveInActiveChain checks whether a backup archive filename is currently protected by any active chain.
func (m *Manager) IsArchiveInActiveChain(relFile string) (bool, string) {
	base := filepath.Base(relFile)
	for _, ch := range m.ListSnapshotChains() {
		for _, node := range ch.ActiveChain {
			if node.Archive == base || node.File == filepath.ToSlash(relFile) {
				return true, ch.TargetPath
			}
		}
	}
	return false, ""
}
