package storage

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type webdavDriver struct {
	baseURL  *url.URL
	username string
	password string
	basePath string
	client   *http.Client
}

func newWebDAVDriver(cfg Config) (*webdavDriver, error) {
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		return nil, errors.New("WebDAV URL 不能为空")
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || u.Host == "" {
		return nil, errors.New("WebDAV URL 格式无效")
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.InsecureSkipVerify},
	}
	return &webdavDriver{
		baseURL:  u,
		username: strings.TrimSpace(cfg.Username),
		password: cfg.Password,
		basePath: CleanBasePath(cfg.BasePath),
		client:   &http.Client{Transport: tr},
	}, nil
}

func (d *webdavDriver) buildURL(rel string, trailingSlash bool) string {
	joined := JoinRemote(d.basePath, rel)
	basePath := strings.TrimRight(d.baseURL.Path, "/")
	fullPath := basePath
	if joined != "" {
		for _, seg := range strings.Split(joined, "/") {
			if seg == "" {
				continue
			}
			fullPath += "/" + url.PathEscape(seg)
		}
	}
	if fullPath == "" {
		fullPath = "/"
	} else if trailingSlash && !strings.HasSuffix(fullPath, "/") {
		fullPath += "/"
	}
	u := *d.baseURL
	u.RawPath = ""
	u.Path = ""
	return u.Scheme + "://" + u.Host + fullPath
}

func (d *webdavDriver) newReq(ctx context.Context, method, targetURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	if d.username != "" || d.password != "" {
		req.SetBasicAuth(d.username, d.password)
	}
	return req, nil
}

func (d *webdavDriver) ensureDirs(ctx context.Context, relDir string) error {
	joined := JoinRemote(d.basePath, relDir)
	if joined == "" {
		return nil
	}
	basePath := strings.TrimRight(d.baseURL.Path, "/")
	cur := basePath
	for _, seg := range strings.Split(joined, "/") {
		if seg == "" {
			continue
		}
		cur += "/" + url.PathEscape(seg)
		dirURL := d.baseURL.Scheme + "://" + d.baseURL.Host + cur + "/"
		req, err := d.newReq(ctx, "MKCOL", dirURL, nil)
		if err != nil {
			return err
		}
		resp, err := d.client.Do(req)
		if err != nil {
			return fmt.Errorf("WebDAV MKCOL 失败: %w", err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		// 201 Created, 405 Already Exists, 200/204/301/302/409 acceptable
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("WebDAV 认证或权限失败 (HTTP %d)", resp.StatusCode)
		}
		if resp.StatusCode >= 500 {
			return fmt.Errorf("WebDAV 服务端错误 (HTTP %d)", resp.StatusCode)
		}
	}
	return nil
}

func (d *webdavDriver) Test(ctx context.Context) error {
	propBody := `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`
	target := d.buildURL("", true)
	req, err := d.newReq(ctx, "PROPFIND", target, strings.NewReader(propBody))
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 WebDAV 失败: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusMultiStatus || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound && d.basePath != "" {
		if err := d.ensureDirs(ctx, ""); err != nil {
			return err
		}
		req2, err := d.newReq(ctx, "PROPFIND", target, strings.NewReader(propBody))
		if err != nil {
			return err
		}
		req2.Header.Set("Depth", "0")
		req2.Header.Set("Content-Type", "application/xml; charset=utf-8")
		resp2, err := d.client.Do(req2)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp2.Body, 4096))
		_ = resp2.Body.Close()
		if resp2.StatusCode == http.StatusMultiStatus || (resp2.StatusCode >= 200 && resp2.StatusCode < 300) {
			return nil
		}
		return fmt.Errorf("WebDAV 测试失败 (HTTP %d)", resp2.StatusCode)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("WebDAV 认证失败，请检查用户名与密码 (HTTP %d)", resp.StatusCode)
	}
	return fmt.Errorf("WebDAV 连接失败 (HTTP %d)", resp.StatusCode)
}

func (d *webdavDriver) Upload(ctx context.Context, relPath string, r io.Reader, size int64) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("上传路径无效")
	}
	dir := path.Dir(clean)
	if dir == "." {
		dir = ""
	}
	if err := d.ensureDirs(ctx, dir); err != nil {
		return err
	}
	target := d.buildURL(clean, false)
	req, err := d.newReq(ctx, http.MethodPut, target, r)
	if err != nil {
		return err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("WebDAV 上传失败: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	msg := strings.TrimSpace(string(body))
	if msg != "" {
		return fmt.Errorf("WebDAV 上传失败 (HTTP %d): %s", resp.StatusCode, msg)
	}
	return fmt.Errorf("WebDAV 上传失败 (HTTP %d)", resp.StatusCode)
}

func (d *webdavDriver) Download(ctx context.Context, relPath string) (io.ReadCloser, int64, error) {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return nil, 0, errors.New("下载路径无效")
	}
	req, err := d.newReq(ctx, http.MethodGet, d.buildURL(clean, false), nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("WebDAV 下载失败: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.Body, resp.ContentLength, nil
	}
	_ = resp.Body.Close()
	return nil, 0, fmt.Errorf("WebDAV 下载失败 (HTTP %d)", resp.StatusCode)
}

func (d *webdavDriver) Delete(ctx context.Context, relPath string) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("删除路径无效")
	}
	req, err := d.newReq(ctx, http.MethodDelete, d.buildURL(clean, false), nil)
	if err != nil {
		return err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("WebDAV 删除失败: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	_ = resp.Body.Close()
	if (resp.StatusCode >= 200 && resp.StatusCode < 300) || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("WebDAV 删除失败 (HTTP %d)", resp.StatusCode)
}

func (d *webdavDriver) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	cleanPref, err := SanitizeRelPath(prefix)
	if err != nil {
		return nil, err
	}
	propBody := `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:getcontentlength/><d:getlastmodified/><d:resourcetype/></d:prop></d:propfind>`
	target := d.buildURL(cleanPref, true)
	req, err := d.newReq(ctx, "PROPFIND", target, strings.NewReader(propBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("列出 WebDAV 目录失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return []ObjectInfo{}, nil
	}
	if resp.StatusCode != http.StatusMultiStatus && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return nil, fmt.Errorf("WebDAV PROPFIND 失败 (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return d.parsePropfind(data, cleanPref)
}

func (d *webdavDriver) parsePropfind(data []byte, reqPrefix string) ([]ObjectInfo, error) {
	type davResp struct {
		Href     string
		Size     int64
		ModTime  int64
		IsDir    bool
	}
	var responses []davResp
	dec := xml.NewDecoder(bytes.NewReader(data))
	var cur *davResp
	var inTag string
	inResourceType := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析 WebDAV XML 失败: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			switch name {
			case "response":
				cur = &davResp{}
			case "href", "getcontentlength", "getlastmodified":
				inTag = name
			case "resourcetype":
				inResourceType = true
			case "collection":
				if cur != nil && inResourceType {
					cur.IsDir = true
				}
			}
		case xml.CharData:
			if cur == nil || inTag == "" {
				continue
			}
			txt := strings.TrimSpace(string(t))
			switch inTag {
			case "href":
				cur.Href += txt
			case "getcontentlength":
				if v, err := strconv.ParseInt(txt, 10, 64); err == nil {
					cur.Size = v
				}
			case "getlastmodified":
				for _, layout := range []string{http.TimeFormat, time.RFC1123, time.RFC1123Z, time.RFC3339} {
					if tm, err := time.Parse(layout, txt); err == nil {
						cur.ModTime = tm.Unix()
						break
					}
				}
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == inTag {
				inTag = ""
			}
			if name == "resourcetype" {
				inResourceType = false
			}
			if name == "response" && cur != nil {
				responses = append(responses, *cur)
				cur = nil
			}
		}
	}

	rootPath := strings.TrimRight(d.baseURL.Path, "/")
	if d.basePath != "" {
		rootPath += "/" + d.basePath
	}
	rootPath = strings.TrimRight(rootPath, "/")

	selfRel := strings.Trim(reqPrefix, "/")

	var out []ObjectInfo
	for _, r := range responses {
		hrefPath := r.Href
		if u, err := url.Parse(hrefPath); err == nil && u.Path != "" {
			hrefPath = u.Path
		}
		if decPath, err := url.PathUnescape(hrefPath); err == nil {
			hrefPath = decPath
		}
		hasTrailSlash := strings.HasSuffix(hrefPath, "/")
		trimmed := strings.TrimRight(hrefPath, "/")

		var rel string
		if rootPath == "" {
			rel = strings.TrimLeft(trimmed, "/")
		} else if trimmed == rootPath {
			rel = ""
		} else if strings.HasPrefix(trimmed, rootPath+"/") {
			rel = strings.TrimPrefix(trimmed, rootPath+"/")
		} else {
			continue
		}
		if rel == selfRel || rel == "" {
			continue
		}
		isDir := r.IsDir || hasTrailSlash
		out = append(out, ObjectInfo{
			Key:     rel,
			Name:    path.Base(rel),
			Size:    r.Size,
			ModTime: r.ModTime,
			IsDir:   isDir,
		})
	}
	sortObjects(out)
	return out, nil
}
