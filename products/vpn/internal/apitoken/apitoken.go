// Package apitoken is what an API token is and what it may do. Pure.
package apitoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

// Prefix starts every token, so a leaked one is recognisable.
const Prefix = "vpn_"

const (
	secretBytes = 32
	shownChars  = len(Prefix) + 6
)

// New makes a token: plain is shown once and never stored; shown identifies it
// in lists; hash is what is kept.
func New() (plain, shown string, hash []byte, err error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", nil, fmt.Errorf("apitoken: %w", err)
	}
	plain = Prefix + base64.RawURLEncoding.EncodeToString(b)
	return plain, plain[:shownChars], Hash(plain), nil
}

// Hash is how a token is stored and looked up. The secret is 256 random bits,
// so a plain hash cannot be guessed backwards.
func Hash(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}

// WellFormed spares a database lookup for anything that cannot be a token.
func WellFormed(plain string) bool {
	return strings.HasPrefix(plain, Prefix) && len(plain) == len(Prefix)+base64.RawURLEncoding.EncodedLen(secretBytes)
}

// Scopes are the permissions a token can carry: every one but managing admins.
func Scopes() []admin.Permission {
	return slices.DeleteFunc(admin.All(), func(p admin.Permission) bool { return p == admin.Admins })
}

// May reports whether creator may make a token with these scopes: nobody gives
// more than they hold.
func May(creator admin.Admin, scopes []string) bool {
	for _, s := range scopes {
		p := admin.Permission(s)
		if !slices.Contains(Scopes(), p) || !creator.Can(p) {
			return false
		}
	}
	return len(scopes) > 0
}

// Act is the admin a token acts as: what the token carries AND its creator
// still holds. Removing or narrowing the creator narrows the token.
func Act(creator admin.Admin, scopes []string, readOnly bool) admin.Admin {
	has := func(p admin.Permission) bool { return creator.Can(p) && slices.Contains(scopes, string(p)) }
	return admin.Admin{TelegramID: creator.TelegramID, Perms: admin.Perms{
		Panels: has(admin.Panels), Catalog: has(admin.Catalog), Users: has(admin.Users), Payments: has(admin.Payments),
		Stats: has(admin.Stats), Settings: has(admin.Settings), ReadOnly: readOnly || admin.ReadOnly(creator),
	}}
}
