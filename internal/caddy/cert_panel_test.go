package caddy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"ypanel/internal/config"
	"ypanel/internal/store"
)

func genSelfSignedPEM(t *testing.T, cn string, sans []string, validDays int) (string, string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"TestCA"}},
		DNSNames:     sans,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Duration(validDays) * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(certPEM), string(keyPEM)
}

func TestSaveListDeleteNamedCustomCert(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	_ = cfg.EnsureDirs()
	mgr := NewManager(cfg)

	certPEM, keyPEM := genSelfSignedPEM(t, "*.example.com", []string{"*.example.com", "example.com"}, 90)
	info, err := mgr.SaveNamedCustomCert("wildcard_example", certPEM, keyPEM)
	if err != nil {
		t.Fatalf("SaveNamedCustomCert: %v", err)
	}
	if info.Name != "wildcard_example" || info.Domain != "*.example.com" || info.Status != "valid" {
		t.Fatalf("unexpected cert info: %+v", info)
	}

	// Mismatched key must fail
	_, badKey := genSelfSignedPEM(t, "other.com", nil, 30)
	if _, err := mgr.SaveNamedCustomCert("bad", certPEM, badKey); err == nil {
		t.Fatalf("expected mismatched keypair to fail")
	}

	list := mgr.ListCerts()
	if len(list) != 1 || list[0].Name != "wildcard_example" || list[0].Source != "custom" {
		t.Fatalf("unexpected cert list: %+v", list)
	}

	// Verify RenderSite uses CustomCertName
	st := &store.Site{
		ID:      7,
		Name:    "demo",
		Domains: []string{"app.example.com"},
		Type:    store.SiteTypeStatic,
		TLSMode: store.TLSCustom,
		Enabled: true,
		Config:  store.SiteConfig{RootDir: "demo", CustomCertName: "wildcard_example"},
	}
	out, err := RenderSite(st)
	if err != nil {
		t.Fatalf("RenderSite: %v", err)
	}
	if !strings.Contains(out, "tls /etc/caddy/certs/wildcard_example/fullchain.pem /etc/caddy/certs/wildcard_example/privkey.pem") {
		t.Fatalf("missing custom cert path in rendered Caddyfile:\n%s", out)
	}

	if err := mgr.DeleteNamedCustomCert("wildcard_example"); err != nil {
		t.Fatalf("DeleteNamedCustomCert: %v", err)
	}
	if len(mgr.ListCerts()) != 0 {
		t.Fatalf("expected cert list to be empty after delete")
	}
}

func TestRenderPanelSite(t *testing.T) {
	block, err := RenderPanelSite("panel.example.com", "0.0.0.0:8090")
	if err != nil {
		t.Fatalf("RenderPanelSite: %v", err)
	}
	if !strings.Contains(block, "panel.example.com {") || !strings.Contains(block, "reverse_proxy host.docker.internal:8090") || !strings.Contains(block, "flush_interval -1") {
		t.Fatalf("unexpected panel block:\n%s", block)
	}
	if _, err := RenderPanelSite("https://bad.example.com", "0.0.0.0:8090"); err == nil {
		t.Fatalf("expected scheme in panel domain to be rejected")
	}
}
