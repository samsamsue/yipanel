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
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// GroupStat aggregates file count and total bytes for a top-level subdirectory or file extension.
type GroupStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

// FileSample describes a single file path and size for preview/dry-run panels.
type FileSample struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time,omitempty"`
}

// ArchiveFileEntry stores relative path and size for files inside an archive.
type ArchiveFileEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// DirPreviewReport summarizes what a directory backup job will include and exclude before running.
type DirPreviewReport struct {
	SourceDir     string       `json:"source_dir"`
	Slug          string       `json:"slug"`
	TotalFiles    int          `json:"total_files"`
	TotalBytes    int64        `json:"total_bytes"`
	ExcludedFiles int          `json:"excluded_files"`
	ExcludedBytes int64        `json:"excluded_bytes"`
	TopDirs       []GroupStat  `json:"top_dirs"`
	TopExts       []GroupStat  `json:"top_exts"`
	LargestFiles  []FileSample `json:"largest_files"`
	SampleFiles   []FileSample `json:"sample_files"`
	Truncated     bool         `json:"truncated"`
}

// ChainDryRunReport previews pending incremental changes without creating an archive.
type ChainDryRunReport struct {
	ChainID        string       `json:"chain_id"`
	SourceDir      string       `json:"source_dir"`
	BaseArchive    string       `json:"base_archive"`
	TotalFiles     int          `json:"total_files"`
	TotalBytes     int64        `json:"total_bytes"`
	EstimatedBytes int64        `json:"estimated_bytes"`
	AddedCount     int          `json:"added_count"`
	ModifiedCount  int          `json:"modified_count"`
	DeletedCount   int          `json:"deleted_count"`
	Added          []FileSample `json:"added"`
	Modified       []FileSample `json:"modified"`
	Deleted        []string     `json:"deleted"`
	Truncated      bool         `json:"truncated"`
	WillForceFull  bool         `json:"will_force_full"`
}

func topGroupStats(m map[string]*GroupStat, limit int) []GroupStat {
	out := make([]GroupStat, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func addGroupStat(m map[string]*GroupStat, key string, size int64) {
	st, ok := m[key]
	if !ok {
		st = &GroupStat{Name: key}
		m[key] = st
	}
	st.Count++
	st.Bytes += size
}

func topLevelGroup(relSlash string) string {
	relSlash = strings.TrimLeft(relSlash, "/")
	if idx := strings.IndexByte(relSlash, '/'); idx > 0 {
		return relSlash[:idx] + "/"
	}
	return "(根目录)"
}

func extGroup(relSlash string) string {
	ext := strings.ToLower(path.Ext(relSlash))
	if ext == "" || len(ext) > 12 {
		return "(无扩展名)"
	}
	return ext
}

// PreviewDirectoryBackup scans target directory metadata without writing any archive,
// reporting included/excluded totals, top subdirectories, top extensions, largest files, and samples.
func (m *Manager) PreviewDirectoryBackup(ctx context.Context, target, excludeCSV string) (*DirPreviewReport, error) {
	srcDir, slug, err := m.ResolveBackupSourceDir(target)
	if err != nil {
		return nil, err
	}
	excludes := parseExcludePatterns(excludeCSV)
	backupsAbs, _ := filepath.Abs(m.cfg.BackupsDir())

	rep := &DirPreviewReport{
		SourceDir: srcDir,
		Slug:      slug,
	}
	dirStats := map[string]*GroupStat{}
	extStats := map[string]*GroupStat{}
	var largest []FileSample
	var samples []FileSample

	const maxWalkEntries = 100000
	walked := 0

	err = filepath.Walk(srcDir, func(p string, info os.FileInfo, wErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if wErr != nil {
			if p == srcDir {
				return wErr
			}
			return nil
		}
		walked++
		if walked > maxWalkEntries {
			rep.Truncated = true
			return filepath.SkipAll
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
				// Tally excluded dir size quickly (capped at 5000 files per excluded tree)
				exCnt, exBytes := tallyExcludedDir(ctx, p, 5000)
				rep.ExcludedFiles += exCnt
				rep.ExcludedBytes += exBytes
				return filepath.SkipDir
			}
			if info.Mode().IsRegular() {
				rep.ExcludedFiles++
				rep.ExcludedBytes += info.Size()
			}
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}

		sz := info.Size()
		if info.Mode()&os.ModeSymlink != 0 {
			sz = 0
		}
		rep.TotalFiles++
		rep.TotalBytes += sz
		addGroupStat(dirStats, topLevelGroup(relSlash), sz)
		addGroupStat(extStats, extGroup(relSlash), sz)

		if len(samples) < 40 {
			samples = append(samples, FileSample{Path: relSlash, Size: sz, ModTime: info.ModTime().Unix()})
		}
		// Maintain top 8 largest files
		if len(largest) < 8 || sz > largest[len(largest)-1].Size {
			largest = append(largest, FileSample{Path: relSlash, Size: sz, ModTime: info.ModTime().Unix()})
			sort.Slice(largest, func(i, j int) bool { return largest[i].Size > largest[j].Size })
			if len(largest) > 8 {
				largest = largest[:8]
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, filepath.SkipAll) {
		return nil, fmt.Errorf("预扫描目录失败: %w", err)
	}

	rep.TopDirs = topGroupStats(dirStats, 8)
	rep.TopExts = topGroupStats(extStats, 8)
	rep.LargestFiles = largest
	rep.SampleFiles = samples
	return rep, nil
}

func tallyExcludedDir(ctx context.Context, root string, capFiles int) (int, int64) {
	cnt := 0
	var total int64
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if info.Mode().IsRegular() {
			cnt++
			total += info.Size()
			if cnt >= capFiles {
				return filepath.SkipAll
			}
		}
		return nil
	})
	return cnt, total
}

// PreviewChainPendingChanges compares live disk against a chain's manifest without creating any archive.
func (m *Manager) PreviewChainPendingChanges(ctx context.Context, chainID string) (*ChainDryRunReport, error) {
	mf, _, err := m.loadManifestByID(chainID)
	if err != nil {
		return nil, err
	}
	srcDir, _, err := m.ResolveBackupSourceDir(mf.TargetPath)
	if err != nil {
		return nil, err
	}
	excludes := parseExcludePatterns(mf.ExcludePatterns)
	backupsAbs, _ := filepath.Abs(m.cfg.BackupsDir())

	currentFiles := map[string]manifestFileEntry{}
	var totalBytes int64
	err = filepath.Walk(srcDir, func(p string, info os.FileInfo, wErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if wErr != nil {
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
		sz := info.Size()
		if info.Mode()&os.ModeSymlink != 0 {
			sz = 0
		}
		entry := manifestFileEntry{
			Size:    sz,
			ModTime: info.ModTime().UnixNano(),
			Mode:    uint32(info.Mode()),
		}
		if info.Mode()&os.ModeSymlink != 0 {
			entry.IsLink = true
			entry.LinkTo, _ = os.Readlink(p)
		}
		currentFiles[relSlash] = entry
		totalBytes += sz
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("扫描待变更文件失败: %w", err)
	}

	keep := mf.KeepCount
	if keep < 2 {
		keep = 7
	}
	willFull := mf.BaseArchive == "" || len(mf.ChainFiles) >= keep

	var added, modified []FileSample
	var deleted []string
	var estBytes int64
	addedCnt, modCnt, delCnt := 0, 0, 0
	const maxItems = 200
	truncated := false

	for rel, cur := range currentFiles {
		old, existed := mf.Files[rel]
		if !existed {
			addedCnt++
			estBytes += cur.Size
			if len(added) < maxItems {
				added = append(added, FileSample{Path: rel, Size: cur.Size, ModTime: cur.ModTime / 1e9})
			} else {
				truncated = true
			}
		} else if old.Size != cur.Size || old.ModTime != cur.ModTime || old.IsLink != cur.IsLink || old.LinkTo != cur.LinkTo {
			modCnt++
			estBytes += cur.Size
			if len(modified) < maxItems {
				modified = append(modified, FileSample{Path: rel, Size: cur.Size, ModTime: cur.ModTime / 1e9})
			} else {
				truncated = true
			}
		}
	}
	for rel := range mf.Files {
		if _, still := currentFiles[rel]; !still {
			delCnt++
			if len(deleted) < maxItems {
				deleted = append(deleted, rel)
			} else {
				truncated = true
			}
		}
	}
	sort.Slice(added, func(i, j int) bool { return added[i].Path < added[j].Path })
	sort.Slice(modified, func(i, j int) bool { return modified[i].Path < modified[j].Path })
	sort.Strings(deleted)

	if willFull {
		estBytes = totalBytes
	}

	return &ChainDryRunReport{
		ChainID:        chainID,
		SourceDir:      srcDir,
		BaseArchive:    mf.BaseArchive,
		TotalFiles:     len(currentFiles),
		TotalBytes:     totalBytes,
		EstimatedBytes: estBytes,
		AddedCount:     addedCnt,
		ModifiedCount:  modCnt,
		DeletedCount:   delCnt,
		Added:          added,
		Modified:       modified,
		Deleted:        deleted,
		Truncated:      truncated,
		WillForceFull:  willFull,
	}, nil
}

// ExtractSingleFileFromArchive streams a single file matching targetRelPath out of a .tar.gz archive into w.
// Works identically for local archives and remote S3/WebDAV/SFTP download streams.
func (m *Manager) ExtractSingleFileFromArchive(r io.Reader, targetRelPath string, w io.Writer) (int64, error) {
	want := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(targetRelPath), "\\", "/"), "/")
	if want == "" || strings.Contains(want, "..") {
		return 0, errors.New("非法的提取文件路径")
	}

	gr, err := gzip.NewReader(r)
	if err != nil {
		return 0, fmt.Errorf("解压归档失败: %w", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("读取归档失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		name := strings.TrimLeft(filepath.ToSlash(hdr.Name), "/")
		// Match either exact tar entry name ("slug/sub/a.txt") OR stripped relative path ("sub/a.txt")
		stripped := name
		if idx := strings.IndexByte(name, '/'); idx > 0 {
			stripped = name[idx+1:]
		}
		if name == want || stripped == want {
			return io.Copy(w, tr)
		}
	}
	return 0, fmt.Errorf("归档中未找到文件: %s", want)
}

// InspectArchiveStreamRich parses full/incremental archive contents with subdir/extension stats,
// uncompressed size, and searchable file+size entries (up to 1000).
func (m *Manager) InspectArchiveStreamRich(archiveName string, compressedBytes int64, r io.Reader) (*ArchiveInspection, error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("解压归档失败: %w", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	out := &ArchiveInspection{
		Archive:         archiveName,
		Mode:            BackupModeFull,
		CompressedBytes: compressedBytes,
	}
	dirStats := map[string]*GroupStat{}
	extStats := map[string]*GroupStat{}
	const maxEntries = 1000

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取归档条目失败: %w", err)
		}
		if hdr.Name == ".ypanel-incremental-meta.json" {
			data, rErr := io.ReadAll(io.LimitReader(tr, 4<<20))
			if rErr == nil {
				var meta incrementalMeta
				if json.Unmarshal(data, &meta) == nil {
					out.Mode = BackupModeIncremental
					out.SourceDir = meta.SourceDir
					out.BaseArchive = meta.BaseArchive
					out.ParentArchive = meta.ParentArchive
					out.CreatedAt = meta.CreatedAt
					out.Added = meta.Added
					out.Modified = meta.Modified
					out.Deleted = meta.Deleted
				}
			}
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		name := strings.TrimLeft(filepath.ToSlash(hdr.Name), "/")
		stripped := name
		if idx := strings.IndexByte(name, '/'); idx > 0 {
			stripped = name[idx+1:]
		}
		sz := hdr.Size
		out.TotalEntries++
		out.UncompressedBytes += sz
		addGroupStat(dirStats, topLevelGroup(stripped), sz)
		addGroupStat(extStats, extGroup(stripped), sz)
		if len(out.Entries) < maxEntries {
			out.Entries = append(out.Entries, ArchiveFileEntry{Path: stripped, Size: sz})
			if len(out.Files) < 300 {
				out.Files = append(out.Files, stripped)
			}
		} else {
			out.Truncated = true
		}
	}
	out.TopDirs = topGroupStats(dirStats, 8)
	out.TopExts = topGroupStats(extStats, 8)
	if out.Mode == BackupModeIncremental {
		out.Files = nil
	}
	return out, nil
}
