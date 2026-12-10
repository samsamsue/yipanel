package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

const (
	ProviderS3     = "s3"
	ProviderWebDAV = "webdav"
	ProviderSFTP   = "sftp"
	ProviderLocal  = "local"
)

// Config holds provider-specific settings for a remote storage target.
// Secret fields (SecretKey, Password, PrivateKey) are encrypted at rest by store.Store.
type Config struct {
	// Common
	BasePath           string `json:"base_path,omitempty"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify,omitempty"`

	// S3-compatible (AWS S3 / Cloudflare R2 / MinIO / Aliyun OSS / Tencent COS / B2)
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	AccessKey string `json:"access_key,omitempty"`
	SecretKey string `json:"secret_key,omitempty"`
	PathStyle bool   `json:"path_style,omitempty"`

	// WebDAV (Nextcloud / AList / Synology / OwnCloud)
	URL      string `json:"url,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`

	// SFTP
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`

	// Read-only masked indicators populated for API responses
	HasSecretKey  bool `json:"has_secret_key,omitempty"`
	HasPassword   bool `json:"has_password,omitempty"`
	HasPrivateKey bool `json:"has_private_key,omitempty"`
}

// Masked returns a copy safe to send to the frontend without plaintext secrets.
func (c Config) Masked() Config {
	out := c
	out.HasSecretKey = strings.TrimSpace(c.SecretKey) != ""
	out.HasPassword = strings.TrimSpace(c.Password) != ""
	out.HasPrivateKey = strings.TrimSpace(c.PrivateKey) != ""
	out.SecretKey = ""
	out.Password = ""
	out.PrivateKey = ""
	return out
}

// MergeSecrets keeps existing secrets when incoming edit payload omits them.
func (c *Config) MergeSecrets(existing Config) {
	if strings.TrimSpace(c.SecretKey) == "" {
		c.SecretKey = existing.SecretKey
	}
	if strings.TrimSpace(c.Password) == "" {
		c.Password = existing.Password
	}
	if strings.TrimSpace(c.PrivateKey) == "" {
		c.PrivateKey = existing.PrivateKey
	}
}

// ObjectInfo describes a file or folder in a remote storage target.
type ObjectInfo struct {
	Key     string `json:"key"`      // relative to BasePath, forward slashes, no leading slash
	Name    string `json:"name"`     // base file/dir name
	Size    int64  `json:"size"`     // bytes (0 for directories)
	ModTime int64  `json:"mod_time"` // unix seconds
	IsDir   bool   `json:"is_dir"`
}

// Driver defines the unified operations supported by all storage backends.
type Driver interface {
	Test(ctx context.Context) error
	Upload(ctx context.Context, relPath string, r io.Reader, size int64) error
	Download(ctx context.Context, relPath string) (io.ReadCloser, int64, error)
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
	Delete(ctx context.Context, relPath string) error
}

// NewDriver constructs the matching storage driver for provider and config.
func NewDriver(provider string, cfg Config) (Driver, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProviderS3:
		return newS3Driver(cfg)
	case ProviderWebDAV:
		return newWebDAVDriver(cfg)
	case ProviderSFTP:
		return newSFTPDriver(cfg)
	case ProviderLocal:
		return newLocalDriver(cfg)
	default:
		return nil, fmt.Errorf("不支持的远程存储类型: %s", provider)
	}
}

// SanitizeRelPath normalizes a relative object path and rejects directory traversal.
func SanitizeRelPath(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimLeft(p, "/")
	if p == "" || p == "." {
		return "", nil
	}
	clean := path.Clean(p)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", errors.New("非法的远程路径")
	}
	return clean, nil
}

// CleanBasePath normalizes a remote base path without leading or trailing slash.
func CleanBasePath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.Trim(p, "/")
	if p == "" || p == "." {
		return ""
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return strings.Trim(clean, "/")
}

// JoinRemote joins base and rel using POSIX slashes without leading slash.
func JoinRemote(base, rel string) string {
	base = CleanBasePath(base)
	rel = strings.Trim(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"), "/")
	if base == "" {
		return rel
	}
	if rel == "" {
		return base
	}
	return base + "/" + rel
}

// UploadFile streams a local file on disk to relPath on the driver.
func UploadFile(ctx context.Context, d Driver, relPath, localPath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("打开本地备份文件失败: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("读取文件信息失败: %w", err)
	}
	return d.Upload(ctx, relPath, f, info.Size())
}

// PruneRemote deletes older backups under dirPrefix whose basename begins with filePrefix,
// keeping the newest `keep` files.
func PruneRemote(ctx context.Context, d Driver, dirPrefix, filePrefix string, keep int) (int, error) {
	return PruneRemoteProtected(ctx, d, dirPrefix, filePrefix, keep, nil)
}

// PruneRemoteProtected prunes older backups while never deleting any filename listed in protected.
func PruneRemoteProtected(ctx context.Context, d Driver, dirPrefix, filePrefix string, keep int, protected map[string]bool) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	items, err := d.List(ctx, dirPrefix)
	if err != nil {
		return 0, err
	}
	var matched []ObjectInfo
	for _, it := range items {
		if it.IsDir {
			continue
		}
		if filePrefix == "" || strings.HasPrefix(it.Name, filePrefix) {
			matched = append(matched, it)
		}
	}
	if len(matched) <= keep {
		return 0, nil
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].ModTime != matched[j].ModTime {
			return matched[i].ModTime > matched[j].ModTime
		}
		return matched[i].Name > matched[j].Name
	})
	deleted := 0
	var firstErr error
	for _, it := range matched[keep:] {
		if protected != nil && protected[it.Name] {
			continue
		}
		if err := d.Delete(ctx, it.Key); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		deleted++
	}
	return deleted, firstErr
}
