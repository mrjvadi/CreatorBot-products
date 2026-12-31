// Package platformwiring is the shared platform wiring for product bots:
// per-instance identity with signed ads/membership events, subscription
// entitlement (fail-closed), declarative catalog seed for the creator
// contract, and the scoped log API Nil may read.
//
// Rules (owner, 2026-12-30): the owner is never a money intermediary and
// sells subscriptions only; payment stays in kit/payments (customer sales
// inside a bot) and botpay/wallet on TON (platform subscription, card-to-card
// only inside botpay). No per-bot payment, no shared global secret: every
// instance holds its own Ed25519 private key and the platform registry holds
// only its public key. instance_id comes from the credential (the signer),
// never from a client-supplied field. Services talk over NATS contracts,
// never another service's database.
package platformwiring

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---- per-instance identity and signed events ----

// EventKind is a money-relevant platform event a bot reports.
type EventKind string

const (
	EventAdView       EventKind = "ads.view"
	EventAdMembership EventKind = "ads.membership"
	EventJoin         EventKind = "member.join"
)

// Event is the full signed payload. InstanceID and Product are set by the
// signer from its credential; a receiver must reject an event whose claimed
// instance differs from the registered key that verifies it.
type Event struct {
	InstanceID string    `json:"instance_id"`
	Product    string    `json:"product"`
	Kind       EventKind `json:"kind"`
	SlotID     string    `json:"slot_id"`             // ad/campaign/link slot the event belongs to
	SubjectRef string    `json:"subject_ref"`         // opaque hash of the end user, never a raw id list
	Nonce      string    `json:"nonce"`               // single-use
	IssuedAt   time.Time `json:"issued_at"`           // signer clock; verifier bounds it by server time
	ExpiresAt  time.Time `json:"expires_at"`          //
	Signature  string    `json:"signature,omitempty"` // base64 Ed25519 over canonical()
}

func (e Event) canonical() []byte {
	return []byte(strings.Join([]string{
		"v1", e.InstanceID, e.Product, string(e.Kind), e.SlotID, e.SubjectRef,
		e.Nonce, fmt.Sprint(e.IssuedAt.Unix()), fmt.Sprint(e.ExpiresAt.Unix()),
	}, "\n"))
}

// Identity is one instance's credential. The private key never leaves the
// instance; there is no shared secret between instances or products.
type Identity struct {
	InstanceID string
	Product    string
	priv       ed25519.PrivateKey
}

// NewIdentity generates a fresh per-instance key (provisioning step; the
// public key is registered with the platform, the private key is sealed
// per-instance like the bot token).
func NewIdentity(instanceID, product string) (*Identity, ed25519.PublicKey, error) {
	if instanceID == "" || product == "" {
		return nil, nil, errors.New("platformwiring: instance and product are required")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return &Identity{InstanceID: instanceID, Product: product, priv: priv}, pub, nil
}

// IdentityFromSeed restores an identity from its sealed 32-byte seed.
func IdentityFromSeed(instanceID, product string, seed []byte) (*Identity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("platformwiring: bad seed size")
	}
	return &Identity{InstanceID: instanceID, Product: product, priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// PrivateKey returns the signing key for in-process contract signers
// (e.g. sponsor/v1 event signing). It must never be logged, sent, or
// stored anywhere but the sealed per-instance credential.
func (id *Identity) PrivateKey() ed25519.PrivateKey { return id.priv }

// PublicKey returns the key to register with the platform.
func (id *Identity) PublicKey() ed25519.PublicKey {
	return id.priv.Public().(ed25519.PublicKey)
}

// Sign stamps instance/product from the credential, a fresh nonce and a
// short expiry, then signs the full payload.
func (id *Identity) Sign(kind EventKind, slotID, subjectRef string, now time.Time) (Event, error) {
	if slotID == "" || subjectRef == "" {
		return Event{}, errors.New("platformwiring: slot and subject are required")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Event{}, err
	}
	e := Event{
		InstanceID: id.InstanceID, Product: id.Product, Kind: kind,
		SlotID: slotID, SubjectRef: subjectRef, Nonce: hex.EncodeToString(raw),
		IssuedAt: now.UTC(), ExpiresAt: now.UTC().Add(2 * time.Minute),
	}
	e.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(id.priv, e.canonical()))
	return e, nil
}

// SubjectHash turns an end-user id into the opaque reference events carry.
func SubjectHash(instanceID string, userID int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", instanceID, userID)))
	return hex.EncodeToString(sum[:16])
}

var (
	ErrUnknownInstance = errors.New("platformwiring: unknown instance")
	ErrBadSignature    = errors.New("platformwiring: bad signature")
	ErrReplay          = errors.New("platformwiring: replayed nonce")
	ErrStaleEvent      = errors.New("platformwiring: event outside its time window")
	ErrWrongProduct    = errors.New("platformwiring: product mismatch")
)

// Verifier is the platform side: a registry of per-instance public keys plus
// a nonce replay cache. Server time bounds the event; a sender cannot
// backdate an event to dodge a cap.
type Verifier struct {
	mu     sync.Mutex
	keys   map[string]registeredKey // instance_id -> key+product
	nonces map[string]time.Time     // instance_id+"\n"+nonce -> expiry
	Skew   time.Duration            // allowed clock skew, default 30s
}

type registeredKey struct {
	product string
	pub     ed25519.PublicKey
}

func NewVerifier() *Verifier {
	return &Verifier{keys: map[string]registeredKey{}, nonces: map[string]time.Time{}, Skew: 30 * time.Second}
}

// Register binds a public key to exactly one instance and product.
func (v *Verifier) Register(instanceID, product string, pub ed25519.PublicKey) error {
	if instanceID == "" || product == "" || len(pub) != ed25519.PublicKeySize {
		return errors.New("platformwiring: bad registration")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.keys[instanceID] = registeredKey{product: product, pub: pub}
	return nil
}

// Verify checks signature, product binding, server-time window and replay.
// Only a verified event may count toward ads/membership settlement.
func (v *Verifier) Verify(e Event, serverNow time.Time) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	reg, ok := v.keys[e.InstanceID]
	if !ok {
		return ErrUnknownInstance
	}
	if reg.product != e.Product {
		return ErrWrongProduct
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil || !ed25519.Verify(reg.pub, e.canonical(), sig) {
		return ErrBadSignature
	}
	skew := v.Skew
	if e.IssuedAt.After(serverNow.Add(skew)) || e.ExpiresAt.Before(serverNow.Add(-skew)) ||
		!e.ExpiresAt.After(e.IssuedAt) || e.ExpiresAt.Sub(e.IssuedAt) > 5*time.Minute {
		return ErrStaleEvent
	}
	key := e.InstanceID + "\n" + e.Nonce
	if _, seen := v.nonces[key]; seen {
		return ErrReplay
	}
	for k, exp := range v.nonces { // opportunistic prune
		if exp.Before(serverNow) {
			delete(v.nonces, k)
		}
	}
	v.nonces[key] = e.ExpiresAt
	return nil
}

// ---- subscription entitlement (fail-closed) ----

// Subscription is what the creator/botpay contract answers for one instance.
// The bot never writes platform balance; it only reads entitlement.
type Subscription struct {
	InstanceID string
	Product    string
	Plan       string // "" = free
	PaidUntil  time.Time
}

// EntitlementSource is implemented over the creator NATS contract in
// production (botpay/wallet on TON behind it) and by a fake in tests.
type EntitlementSource interface {
	Subscription(ctx context.Context, instanceID, product string) (Subscription, error)
}

// Gate answers "may this instance use paid features" fail-closed: any error,
// mismatch or expired plan means no. A short cache bounds contract traffic.
type Gate struct {
	Source EntitlementSource
	TTL    time.Duration // default 60s
	mu     sync.Mutex
	cache  map[string]gateEntry
}

type gateEntry struct {
	paid bool
	at   time.Time
}

func (g *Gate) Paid(ctx context.Context, instanceID, product string, now time.Time) bool {
	if g.Source == nil || instanceID == "" || product == "" {
		return false
	}
	ttl := g.TTL
	if ttl <= 0 {
		ttl = time.Minute
	}
	key := instanceID + "\n" + product
	g.mu.Lock()
	if g.cache == nil {
		g.cache = map[string]gateEntry{}
	}
	if ent, ok := g.cache[key]; ok && now.Sub(ent.at) < ttl {
		g.mu.Unlock()
		return ent.paid
	}
	g.mu.Unlock()
	sub, err := g.Source.Subscription(ctx, instanceID, product)
	paid := err == nil && sub.InstanceID == instanceID && sub.Product == product &&
		sub.Plan != "" && sub.PaidUntil.After(now)
	g.mu.Lock()
	g.cache[key] = gateEntry{paid: paid, at: now}
	g.mu.Unlock()
	return paid
}

// ---- catalog seed / creator contract ----

// CatalogEntry is the declarative, idempotent seed one product registers
// with the creator contract. Prices/plans are the owner's decision; a seed
// with PriceSet=false must not be sold as priced.
type CatalogEntry struct {
	Slug         string   `json:"slug"`
	NameFA       string   `json:"name_fa"`
	NameEN       string   `json:"name_en"`
	Capabilities []string `json:"capabilities"`
	Subjects     []string `json:"subjects"` // NATS contract subjects the product uses
	PriceSet     bool     `json:"price_set"`
	// Sellable is false for every bot in this registry until its P0s
	// close and the owner sets prices. A module is never sellable
	// standalone (anonymous inbox: module inside a host bot only).
	Sellable   bool     `json:"sellable"`
	ModuleOnly bool     `json:"module_only,omitempty"`
	HostSlugs  []string `json:"host_slugs,omitempty"`
}

var slugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

// Validate checks the seed is complete and carries English digits only.
func (c CatalogEntry) Validate() error {
	if !slugRe.MatchString(c.Slug) || c.NameFA == "" || c.NameEN == "" {
		return errors.New("platformwiring: catalog slug and fa/en names are required")
	}
	if c.Sellable && !c.PriceSet {
		return errors.New("platformwiring: sellable requires an owner-set price")
	}
	if c.ModuleOnly && (c.Sellable || len(c.HostSlugs) == 0) {
		return errors.New("platformwiring: module-only entry needs hosts and is never sellable standalone")
	}
	if len(c.Capabilities) == 0 || len(c.Subjects) == 0 {
		return errors.New("platformwiring: catalog capabilities and subjects are required")
	}
	for _, s := range append([]string{c.NameFA, c.NameEN}, c.Capabilities...) {
		for _, r := range s {
			if r >= '۰' && r <= '۹' || r >= '٠' && r <= '٩' {
				return errors.New("platformwiring: digits must be English")
			}
		}
	}
	for _, s := range c.Subjects {
		if !strings.HasPrefix(s, "svc.v1.") && !strings.HasPrefix(s, "evt.v1.") {
			return fmt.Errorf("platformwiring: subject %q is not a v1 contract subject (svc.v1.* or evt.v1.*)", s)
		}
	}
	return nil
}

// SeedPlan diffs desired catalog entries against what the creator contract
// already holds, so seeding is idempotent: re-running changes nothing.
func SeedPlan(desired, existing []CatalogEntry) (create, update []CatalogEntry, err error) {
	bySlug := map[string]CatalogEntry{}
	for _, e := range existing {
		bySlug[e.Slug] = e
	}
	for _, d := range desired {
		if err := d.Validate(); err != nil {
			return nil, nil, err
		}
		cur, ok := bySlug[d.Slug]
		switch {
		case !ok:
			create = append(create, d)
		case !sameEntry(cur, d):
			update = append(update, d)
		}
	}
	sort.Slice(create, func(i, j int) bool { return create[i].Slug < create[j].Slug })
	sort.Slice(update, func(i, j int) bool { return update[i].Slug < update[j].Slug })
	return create, update, nil
}

func sameEntry(a, b CatalogEntry) bool {
	return a.Slug == b.Slug && a.NameFA == b.NameFA && a.NameEN == b.NameEN &&
		a.PriceSet == b.PriceSet && a.Sellable == b.Sellable && a.ModuleOnly == b.ModuleOnly &&
		strings.Join(a.Capabilities, ",") == strings.Join(b.Capabilities, ",") &&
		strings.Join(a.Subjects, ",") == strings.Join(b.Subjects, ",")
}

// ---- Nil scoped log API ----

// LogScope binds Nil/support to exactly one customer instance, product and
// page. Anything outside the scope is refused, and secret-shaped fields are
// redacted before a line leaves the bot.
type LogScope struct {
	InstanceID string
	Product    string
	Page       string
}

// LogLine is one scoped log record.
type LogLine struct {
	InstanceID string
	Product    string
	Page       string
	At         time.Time
	Text       string
}

var secretRe = regexp.MustCompile(`(?i)(token|secret|password|api[_-]?key|private[_-]?key|authorization)\s*[:=]\s*\S+`)

// Redact strips secret-shaped values from a log line.
func Redact(s string) string { return secretRe.ReplaceAllString(s, "$1=[redacted]") }

var ErrOutOfScope = errors.New("platformwiring: outside Nil log scope")

// ScopedLogs serves only lines inside the scope. Asking for another
// instance, product or page — or a traversal page — is refused outright,
// not filtered silently, so extraction attempts are visible.
func ScopedLogs(scope LogScope, want LogScope, lines []LogLine) ([]LogLine, error) {
	if scope.InstanceID == "" || want != scope ||
		strings.Contains(want.Page, "..") || strings.Contains(want.Page, "/") && want.Page != scope.Page {
		return nil, ErrOutOfScope
	}
	var out []LogLine
	for _, l := range lines {
		if l.InstanceID == scope.InstanceID && l.Product == scope.Product && l.Page == scope.Page {
			l.Text = Redact(l.Text)
			out = append(out, l)
		}
	}
	return out, nil
}
