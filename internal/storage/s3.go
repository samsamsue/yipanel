package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

type s3Driver struct {
	scheme    string
	host      string
	pathPref  string
	region    string
	bucket    string
	accessKey string
	secretKey string
	basePath  string
	pathStyle bool
	client    *http.Client
}

func newS3Driver(cfg Config) (*s3Driver, error) {
	ep := strings.TrimSpace(cfg.Endpoint)
	if ep == "" {
		return nil, errors.New("S3 Endpoint 不能为空")
	}
	if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
		ep = "https://" + ep
	}
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return nil, errors.New("S3 Endpoint 格式无效")
	}
	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" {
		return nil, errors.New("Bucket 名称不能为空")
	}
	ak := strings.TrimSpace(cfg.AccessKey)
	sk := strings.TrimSpace(cfg.SecretKey)
	if ak == "" || sk == "" {
		return nil, errors.New("Access Key 与 Secret Key 不能为空")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.InsecureSkipVerify},
	}
	return &s3Driver{
		scheme:    u.Scheme,
		host:      u.Host,
		pathPref:  strings.TrimRight(u.Path, "/"),
		region:    region,
		bucket:    bucket,
		accessKey: ak,
		secretKey: sk,
		basePath:  CleanBasePath(cfg.BasePath),
		pathStyle: cfg.PathStyle,
		client:    &http.Client{Transport: tr},
	}, nil
}

func (d *s3Driver) targetHostAndPath(key string) (string, string) {
	key = strings.TrimLeft(key, "/")
	if d.pathStyle {
		p := d.pathPref + "/" + awsURIEncode(d.bucket, true)
		if key != "" {
			p += "/" + awsURIEncode(key, false)
		} else {
			p += "/"
		}
		return d.host, p
	}
	host := d.bucket + "." + d.host
	p := "/"
	if key != "" {
		p = "/" + awsURIEncode(key, false)
	}
	return host, p
}

func (d *s3Driver) signAndDo(ctx context.Context, method, key string, query url.Values, body io.Reader, contentLen int64, payloadHash string) (*http.Response, error) {
	host, canonicalURI := d.targetHostAndPath(key)
	canonicalQuery := buildCanonicalQuery(query)

	rawURL := d.scheme + "://" + host + canonicalURI
	if canonicalQuery != "" {
		rawURL += "?" + canonicalQuery
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Host = host
	if contentLen >= 0 {
		req.ContentLength = contentLen
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/octet-stream")
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	if payloadHash == "" {
		payloadHash = emptySHA256
	}
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	crHash := sha256Hex([]byte(canonicalRequest))
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, d.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		crHash,
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+d.secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(d.region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		d.accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)

	return d.client.Do(req)
}

func (d *s3Driver) Test(ctx context.Context) error {
	q := url.Values{}
	q.Set("list-type", "2")
	q.Set("max-keys", "1")
	if d.basePath != "" {
		q.Set("prefix", d.basePath+"/")
	}
	resp, err := d.signAndDo(ctx, http.MethodGet, "", q, nil, 0, emptySHA256)
	if err != nil {
		return fmt.Errorf("连接 S3 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return parseS3Error(resp)
}

func (d *s3Driver) Upload(ctx context.Context, relPath string, r io.Reader, size int64) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("上传目标路径无效")
	}
	key := JoinRemote(d.basePath, clean)

	payloadHash := "UNSIGNED-PAYLOAD"
	var bodyReader io.Reader = r
	if rs, ok := r.(io.ReadSeeker); ok {
		h := sha256.New()
		n, err := io.Copy(h, rs)
		if err != nil {
			return fmt.Errorf("计算校验和失败: %w", err)
		}
		if _, err := rs.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("重置文件流失败: %w", err)
		}
		payloadHash = hex.EncodeToString(h.Sum(nil))
		if size <= 0 {
			size = n
		}
	} else if size >= 0 && size <= 32<<20 {
		// Buffer modest payloads to compute exact SHA256 for broad S3 provider compatibility
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		payloadHash = sha256Hex(data)
		size = int64(len(data))
		bodyReader = bytes.NewReader(data)
	}

	resp, err := d.signAndDo(ctx, http.MethodPut, key, nil, bodyReader, size, payloadHash)
	if err != nil {
		return fmt.Errorf("上传至 S3 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return parseS3Error(resp)
}

func (d *s3Driver) Download(ctx context.Context, relPath string) (io.ReadCloser, int64, error) {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return nil, 0, errors.New("下载路径无效")
	}
	key := JoinRemote(d.basePath, clean)
	resp, err := d.signAndDo(ctx, http.MethodGet, key, nil, nil, 0, emptySHA256)
	if err != nil {
		return nil, 0, fmt.Errorf("从 S3 下载失败: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.Body, resp.ContentLength, nil
	}
	defer resp.Body.Close()
	return nil, 0, parseS3Error(resp)
}

type s3ListResult struct {
	Contents []struct {
		Key          string `xml:"Key"`
		Size         int64  `xml:"Size"`
		LastModified string `xml:"LastModified"`
	} `xml:"Contents"`
	CommonPrefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
}

func (d *s3Driver) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	cleanPref, err := SanitizeRelPath(prefix)
	if err != nil {
		return nil, err
	}
	fullPrefix := JoinRemote(d.basePath, cleanPref)
	if fullPrefix != "" && !strings.HasSuffix(fullPrefix, "/") {
		fullPrefix += "/"
	}

	q := url.Values{}
	q.Set("list-type", "2")
	q.Set("delimiter", "/")
	q.Set("max-keys", "1000")
	if fullPrefix != "" {
		q.Set("prefix", fullPrefix)
	}
	resp, err := d.signAndDo(ctx, http.MethodGet, "", q, nil, 0, emptySHA256)
	if err != nil {
		return nil, fmt.Errorf("列出 S3 对象失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseS3Error(resp)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var parsed s3ListResult
	if err := xml.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("解析 S3 列表 XML 失败: %w", err)
	}

	baseStrip := ""
	if d.basePath != "" {
		baseStrip = d.basePath + "/"
	}

	out := make([]ObjectInfo, 0, len(parsed.CommonPrefixes)+len(parsed.Contents))
	for _, cp := range parsed.CommonPrefixes {
		rel := strings.TrimSuffix(strings.TrimPrefix(cp.Prefix, baseStrip), "/")
		if rel == "" {
			continue
		}
		out = append(out, ObjectInfo{
			Key:   rel,
			Name:  path.Base(rel),
			IsDir: true,
		})
	}
	for _, obj := range parsed.Contents {
		if strings.HasSuffix(obj.Key, "/") || obj.Key == fullPrefix {
			continue
		}
		rel := strings.TrimPrefix(obj.Key, baseStrip)
		if rel == "" {
			continue
		}
		var ts int64
		if t, err := time.Parse(time.RFC3339, obj.LastModified); err == nil {
			ts = t.Unix()
		} else if t, err := time.Parse(time.RFC3339Nano, obj.LastModified); err == nil {
			ts = t.Unix()
		}
		out = append(out, ObjectInfo{
			Key:     rel,
			Name:    path.Base(rel),
			Size:    obj.Size,
			ModTime: ts,
			IsDir:   false,
		})
	}
	sortObjects(out)
	return out, nil
}

func (d *s3Driver) Delete(ctx context.Context, relPath string) error {
	clean, err := SanitizeRelPath(relPath)
	if err != nil || clean == "" {
		return errors.New("删除路径无效")
	}
	key := JoinRemote(d.basePath, clean)
	resp, err := d.signAndDo(ctx, http.MethodDelete, key, nil, nil, 0, emptySHA256)
	if err != nil {
		return fmt.Errorf("删除 S3 对象失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return parseS3Error(resp)
}

func parseS3Error(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var s3Err struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if xml.Unmarshal(body, &s3Err) == nil && (s3Err.Code != "" || s3Err.Message != "") {
		return fmt.Errorf("S3 错误 (HTTP %d %s): %s", resp.StatusCode, s3Err.Code, s3Err.Message)
	}
	txt := strings.TrimSpace(string(body))
	if txt != "" {
		return fmt.Errorf("S3 错误 (HTTP %d): %s", resp.StatusCode, txt)
	}
	return fmt.Errorf("S3 请求失败 (HTTP %d)", resp.StatusCode)
}

func awsURIEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (!encodeSlash && c == '/') {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func buildCanonicalQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	type pair struct{ k, v string }
	var pairs []pair
	for k, vs := range q {
		ek := awsURIEncode(k, true)
		if len(vs) == 0 {
			pairs = append(pairs, pair{ek, ""})
		}
		for _, v := range vs {
			pairs = append(pairs, pair{ek, awsURIEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func sortObjects(items []ObjectInfo) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		if !items[i].IsDir && items[i].ModTime != items[j].ModTime {
			return items[i].ModTime > items[j].ModTime
		}
		return items[i].Name < items[j].Name
	})
}
