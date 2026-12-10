package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPGenerateVerifyAndSkew(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) < 26 {
		t.Fatalf("secret too short: %s", secret)
	}
	uri := BuildOTPAuthURI("YiPanel", "admin", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/YiPanel:admin?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	now := time.Unix(1700000000, 0)
	code, err := TOTPCode(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("TOTPCode: %v (%s)", err, code)
	}
	if !VerifyTOTP(secret, code, now) {
		t.Fatalf("expected current code to verify")
	}
	// +30s and -30s skew should verify
	if !VerifyTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatalf("expected +30s skew to verify")
	}
	if !VerifyTOTP(secret, code, now.Add(-30*time.Second)) {
		t.Fatalf("expected -30s skew to verify")
	}
	// +90s should NOT verify
	if VerifyTOTP(secret, code, now.Add(90*time.Second)) {
		t.Fatalf("expected +90s code to be rejected")
	}
}

func TestRecoveryCodesConsume(t *testing.T) {
	plain, hashes, err := GenerateRecoveryCodes(6)
	if err != nil || len(plain) != 6 || len(hashes) != 6 {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	ok, rem := ConsumeRecoveryCode(strings.ToLower(strings.ReplaceAll(plain[2], "-", " ")), hashes)
	if !ok || len(rem) != 5 {
		t.Fatalf("expected match and 5 remaining, got ok=%v len=%d", ok, len(rem))
	}
	// Reusing same code must fail
	ok2, _ := ConsumeRecoveryCode(plain[2], rem)
	if ok2 {
		t.Fatalf("reused recovery code should fail")
	}
}
