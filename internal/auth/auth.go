package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
	"ypanel/internal/store"
)

const (
	CookieName  = "ypanel_session"
	SessionTTL  = 7 * 24 * time.Hour
	MaxFailures = 5
	LockWindow  = 15 * time.Minute
)

type Manager struct {
	store  *store.Store
	secret []byte

	mu       sync.Mutex
	attempts map[string]*attemptInfo
}

type attemptInfo struct {
	failures  int
	lockedTil time.Time
	lastSeen  time.Time
}

func NewManager(st *store.Store) (*Manager, error) {
	secHex, err := st.GetSetting("session_secret")
	if errors.Is(err, store.ErrNotFound) || len(secHex) < 32 {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		secHex = hex.EncodeToString(buf)
		if err := st.SetSetting("session_secret", secHex); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	secBytes, err := hex.DecodeString(secHex)
	if err != nil {
		secBytes = []byte(secHex)
	}

	return &Manager{
		store:    st,
		secret:   secBytes,
		attempts: make(map[string]*attemptInfo),
	}, nil
}

// HashPassword uses Argon2id with random 16-byte salt.
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, 2, 64*1024, 2, 32)
	return fmt.Sprintf("argon2id$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 2, 64*1024, 2, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// CheckRateLimit returns remaining lockout duration if IP is currently blocked.
func (m *Manager) CheckRateLimit(ip string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if info, ok := m.attempts[ip]; ok {
		if now.Before(info.lockedTil) {
			return info.lockedTil.Sub(now)
		}
	}
	return 0
}

func (m *Manager) RecordFailure(ip string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	info, ok := m.attempts[ip]
	if !ok || now.Sub(info.lastSeen) > LockWindow {
		info = &attemptInfo{}
		m.attempts[ip] = info
	}
	info.failures++
	info.lastSeen = now
	if info.failures >= MaxFailures {
		info.lockedTil = now.Add(LockWindow)
		info.failures = 0
	}
}

func (m *Manager) ClearFailures(ip string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.attempts, ip)
}

func (m *Manager) IssueSession(w http.ResponseWriter, r *http.Request, userID int64) {
	exp := time.Now().Add(SessionTTL).Unix()
	payload := fmt.Sprintf("%d:%d", userID, exp)
	sig := m.sign(payload)
	token := base64.RawURLEncoding.EncodeToString([]byte(payload + ":" + sig))

	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
		MaxAge:   int(SessionTTL.Seconds()),
	})
}

func (m *Manager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (m *Manager) AuthenticateRequest(r *http.Request) (*store.User, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, errors.New("missing session")
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil, errors.New("malformed session")
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 {
		return nil, errors.New("invalid session format")
	}
	payload := parts[0] + ":" + parts[1]
	expectedSig := m.sign(payload)
	if subtle.ConstantTimeCompare([]byte(parts[2]), []byte(expectedSig)) != 1 {
		return nil, errors.New("invalid signature")
	}
	uid, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil, errors.New("invalid uid")
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return nil, errors.New("session expired")
	}
	return m.store.GetUserByID(uid)
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
