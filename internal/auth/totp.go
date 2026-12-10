package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30
	totpDigits = 6
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret generates a cryptographically random 160-bit Base32 TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(buf), nil
}

// BuildOTPAuthURI builds a standard otpauth://totp URI compatible with Google Authenticator, Authy, 1Password, etc.
func BuildOTPAuthURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", normalizeTOTPSecret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

func normalizeTOTPSecret(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.TrimRight(s, "=")
	return s
}

// TOTPCode computes the 6-digit RFC 6238 TOTP code at timestamp t.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := base32NoPad.DecodeString(normalizeTOTPSecret(secret))
	if err != nil || len(key) < 10 {
		return "", fmt.Errorf("invalid TOTP secret")
	}
	counter := uint64(t.Unix() / totpPeriod)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	otp := binCode % 1000000
	return fmt.Sprintf("%06d", otp), nil
}

// VerifyTOTP validates a 6-digit TOTP code allowing +-1 time step (30s) clock skew.
func VerifyTOTP(secret, code string, now time.Time) bool {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(code, " ", ""), "-", ""))
	if len(clean) != totpDigits {
		return false
	}
	for _, delta := range []int64{-totpPeriod, 0, totpPeriod} {
		expected, err := TOTPCode(secret, now.Add(time.Duration(delta)*time.Second))
		if err == nil && subtle.ConstantTimeCompare([]byte(clean), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

// GenerateRecoveryCodes generates n one-time recovery codes (XXXX-XXXX) and their SHA-256 hex hashes.
func GenerateRecoveryCodes(n int) ([]string, []string, error) {
	if n <= 0 {
		n = 8
	}
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	plain := make([]string, 0, n)
	hashes := make([]string, 0, n)
	buf := make([]byte, 8)
	for i := 0; i < n; i++ {
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		var sb strings.Builder
		for j := 0; j < 8; j++ {
			if j == 4 {
				sb.WriteByte('-')
			}
			sb.WriteByte(alphabet[int(buf[j])%len(alphabet)])
		}
		code := sb.String()
		plain = append(plain, code)
		hashes = append(hashes, hashRecoveryCode(code))
	}
	return plain, hashes, nil
}

func hashRecoveryCode(code string) string {
	norm := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(code, "-", ""), " ", "")))
	sum := sha256.Sum256([]byte("ypanel-recovery-v1:" + norm))
	return hex.EncodeToString(sum[:])
}

// ConsumeRecoveryCode checks if input matches any stored recovery hash and returns remaining hashes.
func ConsumeRecoveryCode(input string, storedHashes []string) (bool, []string) {
	cand := hashRecoveryCode(input)
	matchedIdx := -1
	for i, h := range storedHashes {
		if subtle.ConstantTimeCompare([]byte(cand), []byte(h)) == 1 {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		return false, storedHashes
	}
	rem := make([]string, 0, len(storedHashes)-1)
	rem = append(rem, storedHashes[:matchedIdx]...)
	rem = append(rem, storedHashes[matchedIdx+1:]...)
	return true, rem
}
