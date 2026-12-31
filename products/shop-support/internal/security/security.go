// Package security holds rate limiting, signed expiring panel tokens and
// input validation shared by the bot and the panel.
package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// RateLimiter is a per-key token bucket. Keys are instance+user scoped so
// one shop's flood cannot starve another.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // tokens per second
	burst   float64
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewRateLimiter allows burst actions at once, refilling at rate/second.
func NewRateLimiter(rate, burst float64) *RateLimiter {
	return &RateLimiter{buckets: map[string]*bucket{}, rate: rate, burst: burst, now: time.Now}
}

// Allow reports whether one action for key may proceed now.
func (r *RateLimiter) Allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	b, ok := r.buckets[key]
	if !ok {
		b = &bucket{tokens: r.burst, last: now}
		r.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * r.rate
	if b.tokens > r.burst {
		b.tokens = r.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Panel token: base64(instance|role|expUnix) + "." + base64(HMAC-SHA256).
// Tokens always expire; verification is fail-closed.
var ErrBadToken = errors.New("security: invalid or expired token")

// SignToken mints a panel token for one instance and role.
func SignToken(secret []byte, instanceID, role string, ttl time.Duration, now time.Time) string {
	payload := fmt.Sprintf("%s|%s|%d", instanceID, role, now.Add(ttl).Unix())
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyToken returns instance and role, or ErrBadToken for any problem:
// bad shape, bad signature, expired, empty secret.
func VerifyToken(secret []byte, token string, now time.Time) (instanceID, role string, err error) {
	if len(secret) == 0 {
		return "", "", ErrBadToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", "", ErrBadToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", ErrBadToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", ErrBadToken
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(payload)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return "", "", ErrBadToken
	}
	fields := strings.Split(string(payload), "|")
	if len(fields) != 3 || fields[0] == "" || fields[1] == "" {
		return "", "", ErrBadToken
	}
	exp, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || now.Unix() >= exp {
		return "", "", ErrBadToken
	}
	return fields[0], fields[1], nil
}

// CleanText trims, caps length (runes) and rejects control characters.
// Used for every buyer/owner free-text input.
func CleanText(s string, maxRunes int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("security: empty text")
	}
	if utf8.RuneCountInString(s) > maxRunes {
		return "", errors.New("security: text too long")
	}
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' {
			return "", errors.New("security: control character")
		}
	}
	return s, nil
}

// ValidID checks an identifier coming from a callback or URL: short,
// alphanumeric/dash/underscore only. Prices and ownership are never taken
// from callbacks — only ids, always re-checked against the store.
func ValidID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}
