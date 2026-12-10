package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type localDriver struct {
	root string
}

func newLocalDriver(cfg Config) (*localDriver, error) {
	bp := strings.TrimSpace(cfg.BasePath)
	if bp == "" {
		return nil, errors.New("本地扩展存储路径不能为空")
	}
	abs, err := filepath.Abs(bp)
	if err != nil {
		return nil, fmt.Errorf("本地路径无效: %w", err)
	}
	return &localDriver{root: abs}, nil
}

func (d *localDriver) resolve(rel string) (string, error) {
	clean, err := SanitizeRelPath(rel)
	if err != nil {
		return "", err
	}
	if clean == "" {
		return d.root, nil
	}
	target := filepath.Join(d.root, filepath.FromSlash(clean))
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if abs != d.root && !strings.HasPrefix(abs, d.root+string(os.PathSeparator)) {
		return "", errors.New("路径越界")
	}
	return abs, nil
}

func (d *localDriver) Test(ctx context.Context) error {
	if err := os.MkdirAll(d.root, 0o755); err != nil {
		return fmt.Errorf("无法创建或访问目录 %s: %w", d.root, err)
	}
	probe := filepath.Join(d.root, ".ypanel-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return fmt.Errorf("目录 %s 不可写: %w", d.root, err)
	}
	_ = os.Remove(probe)
	return nil
}

func (d *localDriver) Upload(ctx context.Context, relPath string, r io.Reader, size int64) error {
	abs, err := d.resolve(relPath)
	if err != nil || abs == d.root {
		return errors.New("目标路径无效")
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	tmp := abs + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, abs)
}

func (d *localDriver) Download(ctx context.Context, relPath string) (io.ReadCloser, int64, error) {
	abs, err := d.resolve(relPath)
	if err != nil || abs == d.root {
		return nil, 0, errors.New("下载路径无效")
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

func (d *localDriver) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	cleanPref, err := SanitizeRelPath(prefix)
	if err != nil {
		return nil, err
	}
	dir, err := d.resolve(cleanPref)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ObjectInfo{}, nil
		}
		return nil, err
	}
	out := make([]ObjectInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		key := e.Name()
		if cleanPref != "" {
			key = cleanPref + "/" + e.Name()
		}
		var sz int64
		if !e.IsDir() {
			sz = info.Size()
		}
		out = append(out, ObjectInfo{
			Key:     key,
			Name:    e.Name(),
			Size:    sz,
			ModTime: info.ModTime().Unix(),
			IsDir:   e.IsDir(),
		})
	}
	sortObjects(out)
	return out, nil
}

func (d *localDriver) Delete(ctx context.Context, relPath string) error {
	abs, err := d.resolve(relPath)
	if err != nil || abs == d.root {
		return errors.New("删除路径无效")
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
