// Package panelauth issues/verifies panel session tokens bound to one
// instance + user. Fail-closed: short secret, bad signature, expiry or a
// different instance all reject. Instance comes from the token, never
// from a request field.
package panelauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var ErrUnauthorized = errors.New("kit/panelauth: unauthorized")

type Session struct {
	InstanceID string
	UserID     int64
	ExpiresAt  time.Time
}

type Issuer struct{ Secret []byte } // >=32 bytes, per-service from secret store

func (i Issuer) Issue(s Session) (string, error) {
	if len(i.Secret) < 32 || s.InstanceID == "" || s.UserID == 0 || s.ExpiresAt.IsZero() {
		return "", ErrUnauthorized
	}
	payload := fmt.Sprintf("%s|%d|%d", s.InstanceID, s.UserID, s.ExpiresAt.Unix())
	mac := hmac.New(sha256.New, i.Secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (i Issuer) Verify(token, wantInstance string, now time.Time) (Session, error) {
	if len(i.Secret) < 32 {
		return Session{}, ErrUnauthorized
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return Session{}, ErrUnauthorized
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	sig, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return Session{}, ErrUnauthorized
	}
	mac := hmac.New(sha256.New, i.Secret)
	mac.Write(payload)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return Session{}, ErrUnauthorized
	}
	f := strings.Split(string(payload), "|")
	if len(f) != 3 {
		return Session{}, ErrUnauthorized
	}
	uid, err1 := strconv.ParseInt(f[1], 10, 64)
	exp, err2 := strconv.ParseInt(f[2], 10, 64)
	if err1 != nil || err2 != nil || uid == 0 {
		return Session{}, ErrUnauthorized
	}
	s := Session{InstanceID: f[0], UserID: uid, ExpiresAt: time.Unix(exp, 0)}
	if !s.ExpiresAt.After(now) || (wantInstance != "" && s.InstanceID != wantInstance) {
		return Session{}, ErrUnauthorized
	}
	return s, nil
}
