// Package codelink is the named links of a code: a second address of the same
// files, with its own on/off, expiry and limit of people. It is pure; the
// limit itself is enforced by the store, under a row lock.
package codelink

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// MaxName is the longest name of a link, in characters.
const MaxName = 64

// payloadLen letters of a 32-letter alphabet are 80 bits: not guessable, and
// short enough for every callback button that carries it.
const payloadLen = 16

const alphabet = "abcdefghijklmnopqrstuvwxyz234567"

// Link is one named link.
type Link struct {
	ID        int64
	CodeID    code.ID
	Payload   string
	Name      string
	Active    bool
	ExpiresAt time.Time // zero: never
	MaxPeople int       // 0: no limit
	CreatedBy int64
	CreatedAt time.Time
}

// State is whether a link can be used by one person right now.
type State int

// The states.
const (
	OK State = iota
	Off
	Expired
	Full
)

// StateFor is the state for a person, given how many places are taken and
// whether this person already holds one (they are never counted twice).
func (l Link) StateFor(now time.Time, taken int, holds bool) State {
	switch {
	case !l.Active:
		return Off
	case !l.ExpiresAt.IsZero() && !now.Before(l.ExpiresAt):
		return Expired
	case l.MaxPeople > 0 && !holds && taken >= l.MaxPeople:
		return Full
	}
	return OK
}

// ErrName and ErrLimit are what Validate refuses.
var (
	ErrName  = errors.New("a link needs a name of 1 to 64 characters")
	ErrLimit = errors.New("the limit of people cannot be negative")
)

// Validate refuses a link the database would refuse.
func (l Link) Validate() error {
	n := utf8.RuneCountInString(strings.TrimSpace(l.Name))
	switch {
	case n == 0 || n > MaxName:
		return ErrName
	case l.MaxPeople < 0:
		return ErrLimit
	}
	return nil
}

// NewPayload is a random payload, unrelated to any code.
func NewPayload() (string, error) {
	b := make([]byte, payloadLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

// ValidPayload says whether s has the shape of a payload, so that only those
// are ever looked up (and a restored file cannot smuggle in another shape).
func ValidPayload(s string) bool {
	if len(s) != payloadLen {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789", r) {
			return false
		}
	}
	return true
}

// Stats is what a link did, from real rows only.
type Stats struct {
	Opened    int
	Received  int
	Downloads int
	Taken     int // places held, what the limit counts
}
