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
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	BackupModeFull        = "full"
	BackupModeIncremental = "incremental"
)

// DirBackupResult describes the outcome of a full or incremental directory backup.
type DirBackupResult struct {
	Backup       *BackupFile `json:"backup,omitempty"`
	Mode         string      `json:"mode"`                    // full | incremental (actual executed mode)
	Skipped      bool        `json:"skipped"`                 // true when incremental found 0 changes
	Slug         string      `json:"slug"`                    // archive subdir under backups/dirs/<slug>/
	SourceDir    string      `json:"source_dir"`              // resolved absolute source path
	BaseArchive  string      `json:"base_archive,omitempty"`  // full archive this incremental depends on
	TotalFiles   int         `json:"total_files"`             // total scanned files in directory
	ChangedFiles int         `json:"changed_files"`           // added + modified files written into archive
	AddedCount   int         `json:"added_count"`
	ModifiedCnt  int         `json:"modified_count"`
	DeletedCount int         `json:"deleted_count"`
	ProtectedSet []string    `json:"protected_set,omitempty"` // archives in active incremental chain (protected from pruning)
}

type manifestFileEntry struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"` // unix nano
	Mode    uint32 `json:"mode"`
	IsLink  bool   `json:"is_link,omitempty"`
	LinkTo  string `json:"link_to,omitempty"`
}

type dirBackupManifest struct {
	JobID           int64                        `json:"job_id,omitempty"`
	Slug            string                       `json:"slug,omitempty"`
	TargetPath      string                       `json:"target_path"`
	BaseArchive     string                       `json:"base_archive"`
	LastArchive     string                       `json:"last_archive"`
	StorageID       int64                        `json:"storage_id,omitempty"`
	ExcludePatterns string                       `json:"exclude_patterns,omitempty"`
	KeepCount       int                          `json:"keep_count,omitempty"`
	ChainFiles      []string                     `json:"chain_files"` // [full, inc1, inc2, ...]
	History         []SnapshotRecord             `json:"history,omitempty"`
	UpdatedAt       int64                        `json:"updated_at"`
	Files           map[string]manifestFileEntry `json:"files"`
}

type incrementalMeta struct {
	Version       int      `json:"version"`
	Mode          string   `json:"mode"`
	SourceDir     string   `json:"source_dir"`
	BaseArchive   string   `json:"base_archive"`
	ParentArchive string   `json:"parent_archive"`
	CreatedAt     string   `json:"created_at"`
	Added         []string `json:"added"`
	Modified      []string `json:"modified"`
	Deleted       []string `json:"deleted"`
}

var dirSlugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// ListSiteDirs returns immediate subdirectory names under SitesWWWDir for quick selection.
func (m *Manager) ListSiteDirs() []string {
	entries, err := os.ReadDir(m.cfg.SitesWWWDir())
	if err != nil {
		return []string{}
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	return dirs
}

// ListBackupQuickDirs returns curated quick-pick directory paths (www sites, stacks, data).
func (m *Manager) ListBackupQuickDirs() []map[string]string {
	var out []map[string]string
	for _, d := range m.ListSiteDirs() {
		out = append(out, map[string]string{
			"label": "站点: " + d,
			"path":  filepath.Join(m.cfg.SitesWWWDir(), d),
		})
	}
	if entries, err := os.ReadDir(m.cfg.StacksDir()); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				out = append(out, map[string]string{
					"label": "环境栈: " + e.Name(),
					"path":  filepath.Join(m.cfg.StacksDir(), e.Name()),
				})
			}
		}
	}
	out = append(out, map[string]string{
		"label": "面板数据目录 (data)",
		"path":  filepath.Join(m.cfg.DataDir, "data"),
	})
	return out
}

// ResolveBackupSourceDir accepts either an absolute directory path, a path relative to DataDir,
// or (for backwards compatibility with site_backup) a directory name under SitesWWWDir.
func (m *Manager) ResolveBackupSourceDir(target string) (string, string, error) {
	raw := strings.TrimSpace(target)
	if raw == "" {
		return "", "", errors.New("请指定要备份的目录路径")
	}
	var candidate string
	if filepath.IsAbs(raw) {
		candidate = filepath.Clean(raw)
	} else {
		cleanRel := filepath.Clean(filepath.FromSlash(strings.TrimLeft(raw, "/")))
		if cleanRel == "." || strings.HasPrefix(cleanRel, "..") {
			return "", "", errors.New("相对路径不能包含 ..")
		}
		// 1. Check under SitesWWWDir first (backwards compatibility for site_backup="my-site")
		wwwCand := filepath.Join(m.cfg.SitesWWWDir(), cleanRel)
		dataCand := filepath.Join(m.cfg.DataDir, cleanRel)
		if st, err := os.Stat(wwwCand); err == nil && st.IsDir() {
			candidate = wwwCand
		} else if st, err := os.Stat(dataCand); err == nil && st.IsDir() {
			candidate = dataCand
		} else {
			return "", "", fmt.Errorf("目标目录不存在: %s", raw)
		}
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", "", fmt.Errorf("解析目录路径失败: %w", err)
	}
	if abs == "/" || abs == filepath.VolumeName(abs)+string(os.PathSeparator) {
		return "", "", errors.New("出于安全保护，禁止直接备份整个系统根目录 /")
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", "", fmt.Errorf("目录不可访问: %w", err)
	}
	if !st.IsDir() {
		return "", "", fmt.Errorf("目标路径不是目录: %s", abs)
	}
	slug := strings.Trim(dirSlugRe.ReplaceAllString(filepath.Base(abs), "-"), "-._")
	if slug == "" {
		slug = "dir"
	}
	return abs, slug, nil
}

// BackupDirectory keeps backwards compatibility for simple full site backups.
func (m *Manager) BackupDirectory(ctx context.Context, target string, keepCount int) (*BackupFile, error) {
	res, err := m.BackupDirectoryWithOptions(ctx, 0, target, BackupModeFull, "", keepCount)
	if err != nil {
		return nil, err
	}
	return res.Backup, nil
}

// BackupDirectoryWithOptions creates a full or incremental .tar.gz archive of any target directory.
// For incremental mode, it compares against a persisted manifest under <DataDir>/data/backup-manifests/.
// When no previous full baseline exists or the incremental chain reaches the rotation cap, it automatically
// creates a fresh full baseline archive so every incremental chain remains cleanly restorable.
func (m *Manager) BackupDirectoryWithOptions(ctx context.Context, jobID int64, target, mode, excludeCSV string, keepCount int) (*DirBackupResult, error) {
	srcDir, slug, err := m.ResolveBackupSourceDir(target)
	if err != nil {
		return nil, err
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != BackupModeIncremental {
		mode = BackupModeFull
	}
	if keepCount <= 0 {
		keepCount = 7
	}
	excludes := parseExcludePatterns(excludeCSV)

	// Guard against self-recursion if source dir contains BackupsDir
	backupsAbs, _ := filepath.Abs(m.cfg.BackupsDir())
	manifestDir := filepath.Join(m.cfg.DataDir, "data", "backup-manifests")
	_ = os.MkdirAll(manifestDir, 0o755)
	manifestKey := slug
	if jobID > 0 {
		manifestKey = fmt.Sprintf("job-%d-%s", jobID, slug)
	}
	manifestPath := filepath.Join(manifestDir, manifestKey+".json")

	// Scan current directory state
	currentFiles := make(map[string]manifestFileEntry)
	err = filepath.Walk(srcDir, func(p string, info os.FileInfo, wErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if wErr != nil {
			// Skip unreadable transient files only if not root
			if p == srcDir {
				return wErr
			}
			return nil
		}
		absP, _ := filepath.Abs(p)
		if absP == backupsAbs || strings.HasPrefix(absP, backupsAbs+string(os.PathSeparator)) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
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
			return nil
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		entry := manifestFileEntry{
			Size:    info.Size(),
			ModTime: info.ModTime().UnixNano(),
			Mode:    uint32(info.Mode()),
		}
		if info.Mode()&os.ModeSymlink != 0 {
			entry.IsLink = true
			entry.LinkTo, _ = os.Readlink(p)
		}
		currentFiles[relSlash] = entry
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("扫描目录失败: %w", err)
	}

	// Determine effective mode (full vs incremental)
	var prevManifest *dirBackupManifest
	if mode == BackupModeIncremental {
		if raw, rErr := os.ReadFile(manifestPath); rErr == nil {
			var pm dirBackupManifest
			if json.Unmarshal(raw, &pm) == nil && pm.TargetPath == srcDir && pm.BaseArchive != "" {
				prevManifest = &pm
			}
		}
	}

	bDir := filepath.Join(m.cfg.BackupsDir(), "dirs", slug)
	if err := os.MkdirAll(bDir, 0o755); err != nil {
		return nil, err
	}

	// Rotate into a fresh full baseline when:
	// - requested full, OR no prior manifest, OR chain reached max incremental length (min 6 or keepCount-1)
	maxChain := keepCount
	if maxChain < 2 {
		maxChain = 2
	}
	actualMode := BackupModeFull
	var added, modified, deleted []string
	if mode == BackupModeIncremental && prevManifest != nil && len(prevManifest.ChainFiles) < maxChain {
		actualMode = BackupModeIncremental
		for rel, cur := range currentFiles {
			old, existed := prevManifest.Files[rel]
			if !existed {
				added = append(added, rel)
			} else if old.Size != cur.Size || old.ModTime != cur.ModTime || old.IsLink != cur.IsLink || old.LinkTo != cur.LinkTo {
				modified = append(modified, rel)
			}
		}
		for rel := range prevManifest.Files {
			if _, still := currentFiles[rel]; !still {
				deleted = append(deleted, rel)
			}
		}
		sort.Strings(added)
		sort.Strings(modified)
		sort.Strings(deleted)

		if len(added) == 0 && len(modified) == 0 && len(deleted) == 0 {
			return &DirBackupResult{
				Mode:         BackupModeIncremental,
				Skipped:      true,
				Slug:         slug,
				SourceDir:    srcDir,
				BaseArchive:  prevManifest.BaseArchive,
				TotalFiles:   len(currentFiles),
				ProtectedSet: append([]string(nil), prevManifest.ChainFiles...),
			}, nil
		}
	}

	// Collect files to pack
	var toPack []string
	if actualMode == BackupModeFull {
		for rel := range currentFiles {
			toPack = append(toPack, rel)
		}
		sort.Strings(toPack)
	} else {
		toPack = append(toPack, added...)
		toPack = append(toPack, modified...)
		sort.Strings(toPack)
	}

	ts := time.Now().Format("20060102-150405")
	tag := "full"
	if actualMode == BackupModeIncremental {
		tag = "inc"
	}
	filename := fmt.Sprintf("%s-%s-%s.tar.gz", slug, tag, ts)
	targetFile := filepath.Join(bDir, filename)

	f, err := os.OpenFile(targetFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, err
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)

	// Write incremental metadata descriptor inside archive when incremental
	if actualMode == BackupModeIncremental {
		meta := incrementalMeta{
			Version:       1,
			Mode:          BackupModeIncremental,
			SourceDir:     srcDir,
			BaseArchive:   prevManifest.BaseArchive,
			ParentArchive: prevManifest.LastArchive,
			CreatedAt:     time.Now().Format(time.RFC3339),
			Added:         added,
			Modified:      modified,
			Deleted:       deleted,
		}
		metaBytes, _ := json.MarshalIndent(meta, "", "  ")
		metaHdr := &tar.Header{
			Name:    ".ypanel-incremental-meta.json",
			Mode:    0o644,
			Size:    int64(len(metaBytes)),
			ModTime: time.Now(),
		}
		if err := tw.WriteHeader(metaHdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = f.Close()
			_ = os.Remove(targetFile)
			return nil, err
		}
		if _, err := tw.Write(metaBytes); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = f.Close()
			_ = os.Remove(targetFile)
			return nil, err
		}
	}

	var packErr error
	for _, relSlash := range toPack {
		if ctx.Err() != nil {
			packErr = ctx.Err()
			break
		}
		fullPath := filepath.Join(srcDir, filepath.FromSlash(relSlash))
		info, lErr := os.Lstat(fullPath)
		if lErr != nil {
			continue
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, _ = os.Readlink(fullPath)
		}
		hdr, hErr := tar.FileInfoHeader(info, link)
		if hErr != nil {
			packErr = hErr
			break
		}
		hdr.Name = slug + "/" + relSlash
		if err := tw.WriteHeader(hdr); err != nil {
			packErr = err
			break
		}
		if info.Mode().IsRegular() {
			rf, oErr := os.Open(fullPath)
			if oErr != nil {
				packErr = oErr
				break
			}
			_, cErr := io.Copy(tw, rf)
			_ = rf.Close()
			if cErr != nil {
				packErr = cErr
				break
			}
		}
	}

	c1 := tw.Close()
	c2 := gw.Close()
	c3 := f.Close()
	if packErr != nil || c1 != nil || c2 != nil || c3 != nil {
		_ = os.Remove(targetFile)
		if packErr != nil {
			return nil, fmt.Errorf("打包目录失败: %w", packErr)
		}
		if c1 != nil {
			return nil, c1
		}
		if c2 != nil {
			return nil, c2
		}
		return nil, c3
	}

	info, _ := os.Stat(targetFile)
	var sz int64
	if info != nil {
		sz = info.Size()
	}
	relBackupFile := "dirs/" + slug + "/" + filename
	nowUnix := time.Now().Unix()

	// Preserve prior snapshot history across baseline rotations (even if manifest was reset)
	var priorHistory []SnapshotRecord
	var priorStorageID int64
	if prevManifest != nil {
		priorHistory = prevManifest.History
		priorStorageID = prevManifest.StorageID
	} else if rawOld, rErr := os.ReadFile(manifestPath); rErr == nil {
		var oldM dirBackupManifest
		if json.Unmarshal(rawOld, &oldM) == nil {
			priorHistory = oldM.History
			priorStorageID = oldM.StorageID
		}
	}

	recAdded := len(added)
	if actualMode == BackupModeFull {
		recAdded = len(toPack)
	}
	baseArch := filename
	if actualMode == BackupModeIncremental && prevManifest != nil {
		baseArch = prevManifest.BaseArchive
	}
	newRec := SnapshotRecord{
		Archive:       filename,
		File:          relBackupFile,
		Mode:          actualMode,
		BaseArchive:   baseArch,
		Size:          sz,
		CreatedAt:     nowUnix,
		TotalFiles:    len(currentFiles),
		AddedCount:    recAdded,
		ModifiedCount: len(modified),
		DeletedCount:  len(deleted),
		StorageID:     priorStorageID,
		LocalExists:   true,
	}
	hist := append([]SnapshotRecord(nil), priorHistory...)
	hist = append(hist, newRec)
	if len(hist) > 60 {
		hist = hist[len(hist)-60:]
	}

	// Update manifest for incremental tracking
	var nextManifest dirBackupManifest
	if actualMode == BackupModeFull {
		nextManifest = dirBackupManifest{
			JobID:           jobID,
			Slug:            slug,
			TargetPath:      srcDir,
			BaseArchive:     filename,
			LastArchive:     filename,
			StorageID:       priorStorageID,
			ExcludePatterns: excludeCSV,
			KeepCount:       keepCount,
			ChainFiles:      []string{filename},
			History:         hist,
			UpdatedAt:       nowUnix,
			Files:           currentFiles,
		}
	} else {
		chain := append([]string(nil), prevManifest.ChainFiles...)
		chain = append(chain, filename)
		nextManifest = dirBackupManifest{
			JobID:           jobID,
			Slug:            slug,
			TargetPath:      srcDir,
			BaseArchive:     prevManifest.BaseArchive,
			LastArchive:     filename,
			StorageID:       priorStorageID,
			ExcludePatterns: excludeCSV,
			KeepCount:       keepCount,
			ChainFiles:      chain,
			History:         hist,
			UpdatedAt:       nowUnix,
			Files:           currentFiles,
		}
	}
	if mBytes, err := json.Marshal(nextManifest); err == nil {
		_ = os.WriteFile(manifestPath, mBytes, 0o600)
	}

	// Prune older local archives while ALWAYS preserving active incremental chain!
	protected := make(map[string]bool, len(nextManifest.ChainFiles))
	for _, fn := range nextManifest.ChainFiles {
		protected[fn] = true
	}
	m.pruneBackupsProtected(bDir, slug+"-", keepCount, protected)


	res := &DirBackupResult{
		Backup: &BackupFile{
			File:      relBackupFile,
			Stack:     "dir:" + slug,
			Name:      filename,
			Size:      sz,
			CreatedAt: time.Now().Unix(),
		},
		Mode:         actualMode,
		Skipped:      false,
		Slug:         slug,
		SourceDir:    srcDir,
		BaseArchive:  nextManifest.BaseArchive,
		TotalFiles:   len(currentFiles),
		ChangedFiles: len(toPack),
		AddedCount:   len(added),
		ModifiedCnt:  len(modified),
		DeletedCount: len(deleted),
		ProtectedSet: nextManifest.ChainFiles,
	}
	if actualMode == BackupModeFull {
		res.AddedCount = len(toPack)
	}
	return res, nil
}

func (m *Manager) pruneBackupsProtected(dir, prefix string, keep int, protected map[string]bool) {
	if keep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name string
		path string
		mod  int64
	}
	var list []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		if info, err := e.Info(); err == nil {
			list = append(list, item{name: e.Name(), path: filepath.Join(dir, e.Name()), mod: info.ModTime().UnixNano()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod > list[j].mod })
	for i := keep; i < len(list); i++ {
		if protected[list[i].name] {
			continue
		}
		_ = os.Remove(list[i].path)
	}
}

func parseExcludePatterns(csv string) []string {
	var out []string
	for _, raw := range strings.FieldsFunc(csv, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"), "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func matchesExclude(relSlash, baseName string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	segs := strings.Split(relSlash, "/")
	for _, pat := range patterns {
		if pat == baseName || pat == relSlash {
			return true
		}
		if ok, _ := filepath.Match(pat, baseName); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, relSlash); ok {
			return true
		}
		for _, seg := range segs {
			if seg == pat {
				return true
			}
			if ok, _ := filepath.Match(pat, seg); ok {
				return true
			}
		}
	}
	return false
}
