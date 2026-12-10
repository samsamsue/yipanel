package store

import (
	"path/filepath"
	"testing"
)

func TestStoreBackupAndRestoreHotSwap(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "ypanel.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if err := st.SetSetting("acme_email", "ops@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("totp_secret", "JBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}

	snapPath := filepath.Join(dir, "snap.db")
	if err := st.BackupTo(snapPath); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}

	_ = st.SetSetting("acme_email", "changed@example.com")
	_ = st.SetSetting("totp_secret", "OTHERSECRET12345")

	if err := st.RestoreFrom(snapPath, st.SecretKeyPath()); err != nil {
		t.Fatalf("RestoreFrom: %v", err)
	}

	email, _ := st.GetSetting("acme_email")
	totp, _ := st.GetSetting("totp_secret")
	if email != "ops@example.com" || totp != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("restored values mismatch: email=%q totp=%q", email, totp)
	}
}
