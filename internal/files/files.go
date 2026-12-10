package files

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"ypanel/internal/config"
)

var allowedRoots = []string{"www", "stacks", "apps", "backups", "caddy/sites"}

type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime int64  `json:"mod_time"`
}

type Manager struct {
	cfg *config.Config
}

func NewManager(cfg *config.Config) *Manager {
	return &Manager{cfg: cfg}
}

func (m *Manager) AllowedRoots() []string {
	return append([]string(nil), allowedRoots...)
}

// Resolve validates that relPath falls strictly within an allowed root inside DataDir.
func (m *Manager) Resolve(relPath string) (absPath string, cleanRel string, err error) {
	raw := strings.Trim(strings.TrimSpace(filepath.ToSlash(relPath)), "/")
	if raw == "" {
		raw = "www"
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", "", errors.New("非法路径")
	}

	okRoot := false
	for _, r := range allowedRoots {
		if clean == r || strings.HasPrefix(clean, r+"/") {
			okRoot = true
			break
		}
	}
	if !okRoot {
		return "", "", fmt.Errorf("仅允许访问受管目录 (%s)", strings.Join(allowedRoots, ", "))
	}

	baseAbs, err := filepath.Abs(m.cfg.DataDir)
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(clean))
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", "", err
	}
	if targetAbs != baseAbs && !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) {
		return "", "", errors.New("路径越界被拒绝")
	}

	// Ensure existing parent/target symlinks don't escape DataDir
	if evalBase, err := filepath.EvalSymlinks(baseAbs); err == nil {
		check := targetAbs
		for {
			if evalCheck, e := filepath.EvalSymlinks(check); e == nil {
				if evalCheck != evalBase && !strings.HasPrefix(evalCheck, evalBase+string(os.PathSeparator)) {
					return "", "", errors.New("禁止通过符号链接访问沙箱外路径")
				}
				break
			}
			parent := filepath.Dir(check)
			if parent == check {
				break
			}
			check = parent
		}
	}

	return targetAbs, clean, nil
}

func (m *Manager) isRootBucket(cleanRel string) bool {
	for _, r := range allowedRoots {
		if cleanRel == r {
			return true
		}
	}
	return false
}

func (m *Manager) List(relPath string) (string, []Entry, error) {
	abs, clean, err := m.Resolve(relPath)
	if err != nil {
		return "", nil, err
	}
	if m.isRootBucket(clean) {
		_ = os.MkdirAll(abs, 0o755)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return "", nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{
			Name:    e.Name(),
			Path:    clean + "/" + e.Name(),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			Mode:    fmt.Sprintf("%04o", info.Mode().Perm()),
			ModTime: info.ModTime().Unix(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return clean, out, nil
}

func (m *Manager) ReadText(relPath string) (string, string, error) {
	abs, clean, err := m.Resolve(relPath)
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", "", err
	}
	if info.IsDir() {
		return "", "", errors.New("无法以文本打开目录")
	}
	if info.Size() > 2*1024*1024 {
		return "", "", errors.New("文件超过 2MB，暂不支持在线文本编辑")
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", "", err
	}
	return clean, string(data), nil
}

func (m *Manager) WriteText(relPath, content string) (string, error) {
	abs, clean, err := m.Resolve(relPath)
	if err != nil {
		return "", err
	}
	if m.isRootBucket(clean) {
		return "", errors.New("不能覆盖根目录")
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(abs); err == nil {
		mode = info.Mode().Perm()
	} else if filepath.Base(abs) == ".env" {
		mode = 0o600
	}
	return clean, os.WriteFile(abs, []byte(content), mode)
}

func (m *Manager) Mkdir(relPath string) (string, error) {
	abs, clean, err := m.Resolve(relPath)
	if err != nil {
		return "", err
	}
	return clean, os.MkdirAll(abs, 0o755)
}

func (m *Manager) Rename(oldRel, newRel string) error {
	oldAbs, oldClean, err := m.Resolve(oldRel)
	if err != nil {
		return err
	}
	if m.isRootBucket(oldClean) {
		return errors.New("不允许重命名受管根目录")
	}
	newAbs, _, err := m.Resolve(newRel)
	if err != nil {
		return err
	}
	return os.Rename(oldAbs, newAbs)
}

func (m *Manager) Delete(relPath string) error {
	abs, clean, err := m.Resolve(relPath)
	if err != nil {
		return err
	}
	if m.isRootBucket(clean) {
		return errors.New("不允许删除受管根目录")
	}
	return os.RemoveAll(abs)
}

func (m *Manager) SaveUpload(dirRel, filename string, r io.Reader) (string, error) {
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" || base == "." || base == ".." {
		return "", errors.New("无效文件名")
	}
	targetRel := strings.TrimRight(filepath.ToSlash(dirRel), "/") + "/" + base
	abs, clean, err := m.Resolve(targetRel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, io.LimitReader(r, 128*1024*1024)); err != nil {
		return "", err
	}
	return clean, nil
}

// Unzip safely extracts a .zip file into its parent directory with strict ZipSlip protection.
func (m *Manager) Unzip(zipRel string) (int, error) {
	zipAbs, _, err := m.Resolve(zipRel)
	if err != nil {
		return 0, err
	}
	destDir := filepath.Dir(zipAbs)
	zr, err := zip.OpenReader(zipAbs)
	if err != nil {
		return 0, fmt.Errorf("打开压缩包失败: %w", err)
	}
	defer zr.Close()

	count := 0
	for _, f := range zr.File {
		name := filepath.Clean(f.Name)
		if filepath.IsAbs(name) || strings.HasPrefix(name, "..") {
			continue
		}
		target := filepath.Join(destDir, name)
		if target != destDir && !strings.HasPrefix(target, destDir+string(os.PathSeparator)) {
			return count, errors.New("检测到非法压缩包路径 (ZipSlip)")
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return count, err
		}
		rc, err := f.Open()
		if err != nil {
			return count, err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return count, err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 256*1024*1024))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return count, copyErr
		}
		count++
	}
	return count, nil
}

// Chmod changes permissions; when webWritable is true, recursively sets uid/gid 82 (Alpine www-data) and 0775/0664.
func (m *Manager) Chmod(relPath, modeStr string, webWritable bool) error {
	abs, _, err := m.Resolve(relPath)
	if err != nil {
		return err
	}
	if webWritable {
		return filepath.Walk(abs, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil {
				return nil
			}
			_ = os.Chown(p, 82, 82)
			if info.IsDir() {
				_ = os.Chmod(p, 0o775)
			} else {
				_ = os.Chmod(p, 0o664)
			}
			return nil
		})
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(modeStr), 8, 32)
	if err != nil || parsed > 0o777 {
		return errors.New("权限格式错误，例如 0755 或 0644")
	}
	return os.Chmod(abs, os.FileMode(parsed))
}
