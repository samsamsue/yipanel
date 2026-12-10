package caddy

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type CertInfo struct {
	Name      string   `json:"name,omitempty"` // custom cert directory slug (for custom certs)
	Domain    string   `json:"domain"`
	SANs      []string `json:"sans"`
	Issuer    string   `json:"issuer"`
	NotBefore int64    `json:"not_before"`
	NotAfter  int64    `json:"not_after"`
	DaysLeft  int      `json:"days_left"`
	Status    string   `json:"status"` // valid | expiring | expired
	Source    string   `json:"source"` // auto | custom
	Path      string   `json:"path"`
}

// ValidateCertPair parses and verifies that certPEM and keyPEM are a valid matching TLS keypair.
func ValidateCertPair(certPEM, keyPEM string) (CertInfo, error) {
	cBytes := []byte(strings.TrimSpace(certPEM))
	kBytes := []byte(strings.TrimSpace(keyPEM))
	if len(cBytes) == 0 || len(kBytes) == 0 {
		return CertInfo{}, fmt.Errorf("证书内容 (PEM) 和私钥 (KEY) 均不能为空")
	}
	pair, err := tls.X509KeyPair(cBytes, kBytes)
	if err != nil {
		return CertInfo{}, fmt.Errorf("证书与私钥不匹配或格式无效：%w", err)
	}
	if len(pair.Certificate) == 0 {
		return CertInfo{}, fmt.Errorf("未找到有效 X.509 证书链")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return CertInfo{}, fmt.Errorf("解析证书失败：%w", err)
	}
	return certInfoFromX509(leaf, "custom", "", ""), nil
}

// SaveNamedCustomCert validates and persists a reusable custom TLS certificate under CaddyCertsDir/<slug>/.
func (m *Manager) SaveNamedCustomCert(slug, certPEM, keyPEM string) (CertInfo, error) {
	info, err := ValidateCertPair(certPEM, keyPEM)
	if err != nil {
		return CertInfo{}, err
	}
	cleanSlug := SanitizeCertSlug(slug)
	if cleanSlug == "" {
		cleanSlug = SanitizeCertSlug(info.Domain)
	}
	if cleanSlug == "" {
		return CertInfo{}, fmt.Errorf("请填写有效的证书标识名")
	}
	if err := m.cfg.EnsureDirs(); err != nil {
		return CertInfo{}, err
	}
	dir := filepath.Join(m.cfg.CaddyCertsDir(), cleanSlug)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return CertInfo{}, err
	}
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "privkey.pem")
	if err := os.WriteFile(certPath, []byte(strings.TrimSpace(certPEM)+"\n"), 0o644); err != nil {
		return CertInfo{}, err
	}
	if err := os.WriteFile(keyPath, []byte(strings.TrimSpace(keyPEM)+"\n"), 0o600); err != nil {
		return CertInfo{}, err
	}
	info.Name = cleanSlug
	info.Path = certPath
	return info, nil
}

// DeleteNamedCustomCert deletes a previously uploaded custom certificate directory.
func (m *Manager) DeleteNamedCustomCert(slug string) error {
	cleanSlug := SanitizeCertSlug(slug)
	if cleanSlug == "" {
		return fmt.Errorf("无效的证书标识名")
	}
	base := filepath.Clean(m.cfg.CaddyCertsDir())
	target := filepath.Clean(filepath.Join(base, cleanSlug))
	if !strings.HasPrefix(target, base+string(os.PathSeparator)) {
		return fmt.Errorf("非法证书路径")
	}
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return fmt.Errorf("自定义证书不存在：%s", cleanSlug)
	}
	return os.RemoveAll(target)
}

func certInfoFromX509(cert *x509.Certificate, source, name, path string) CertInfo {
	domain := cert.Subject.CommonName
	if domain == "" && len(cert.DNSNames) > 0 {
		domain = cert.DNSNames[0]
	}
	now := time.Now()
	daysLeft := int(math.Floor(cert.NotAfter.Sub(now).Hours() / 24))
	status := "valid"
	if daysLeft < 0 {
		status = "expired"
	} else if daysLeft <= 15 {
		status = "expiring"
	}
	issuer := cert.Issuer.CommonName
	if issuer == "" && len(cert.Issuer.Organization) > 0 {
		issuer = cert.Issuer.Organization[0]
	}
	return CertInfo{
		Name:      name,
		Domain:    domain,
		SANs:      cert.DNSNames,
		Issuer:    issuer,
		NotBefore: cert.NotBefore.Unix(),
		NotAfter:  cert.NotAfter.Unix(),
		DaysLeft:  daysLeft,
		Status:    status,
		Source:    source,
		Path:      path,
	}
}

// ListCerts scans both Caddy's auto-managed cert storage and custom uploaded cert directory.
func (m *Manager) ListCerts() []CertInfo {
	seen := make(map[string]CertInfo)
	scanRoots := []struct {
		dir    string
		source string
	}{
		{filepath.Join(m.cfg.CaddyDataDir(), "caddy", "certificates"), "auto"},
		{m.cfg.CaddyCertsDir(), "custom"},
	}

	for _, root := range scanRoots {
		_ = filepath.WalkDir(root.dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".crt" && ext != ".pem" {
				return nil
			}
			if strings.Contains(strings.ToLower(d.Name()), "key") {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			block, _ := pem.Decode(data)
			if block == nil || block.Type != "CERTIFICATE" {
				return nil
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil
			}
			name := ""
			if root.source == "custom" {
				rel, rErr := filepath.Rel(root.dir, filepath.Dir(p))
				if rErr == nil && rel != "." && rel != "" {
					name = filepath.ToSlash(rel)
				}
			}
			info := certInfoFromX509(cert, root.source, name, p)
			if info.Domain == "" {
				return nil
			}
			key := info.Source + ":" + info.Domain
			if info.Source == "custom" && info.Name != "" {
				key = "custom:" + info.Name
			}
			if prev, exists := seen[key]; !exists || info.NotAfter > prev.NotAfter {
				seen[key] = info
			}
			return nil
		})
	}

	out := make([]CertInfo, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].DaysLeft < out[j].DaysLeft
	})
	return out
}
