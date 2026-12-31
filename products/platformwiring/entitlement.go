package platformwiring

// Dynamic entitlement wiring (owner 2026-12-31): every product bot that
// builds Runtime gets the live signed-entitlement resolver watched over
// NATS. Guardian, vpn and uploader (and member/promo) read Plan() /
// MandatoryJoinUsed() live; no restart, no static env plan.

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"os"
	"strings"

	"github.com/mrjvadi/products/kit/plantype"
)

// Entitlement is the live resolver for this instance.
func (rt *Runtime) Entitlement() *plantype.Resolver { return rt.entitlement }

// Plan is the effective plan right now: paid only with fresh signed proof.
func (rt *Runtime) Plan() string {
	if rt.entitlement == nil {
		return "free"
	}
	return rt.entitlement.Plan()
}

// MandatoryJoinUsed: free plan uses the mandatory-join lock, paid does not.
func (rt *Runtime) MandatoryJoinUsed() bool { return plantype.Gate(rt.Plan()) }

// startEntitlement builds the resolver from credential identity + bootstrap
// env (issuer pubkey only) and starts the NATS watch when NATS_URL is set.
// Without proof the plan stays fail-closed free.
func (rt *Runtime) startEntitlement(ctx context.Context) {
	r := &plantype.Resolver{InstanceID: rt.Instance}
	if raw := strings.TrimSpace(os.Getenv("ENTITLEMENT_ISSUER_PUBKEY")); raw != "" {
		if key, err := base64.StdEncoding.DecodeString(raw); err == nil && len(key) == ed25519.PublicKeySize {
			r.IssuerKey = ed25519.PublicKey(key)
		}
	}
	if rt.Identity != nil {
		r.InstanceKey = rt.Identity.PrivateKey()
	} else if seedHex := strings.TrimSpace(os.Getenv(EnvInstanceSeed)); seedHex != "" {
		if seed, err := hex.DecodeString(seedHex); err == nil && len(seed) == ed25519.SeedSize {
			r.InstanceKey = ed25519.NewKeyFromSeed(seed)
		}
	}
	rt.entitlement = r
	plantype.SetShared(r)
	wctx, cancel := context.WithCancel(ctx)
	rt.entitlementCancel = cancel
	conn, err := r.StartWatchFromEnv(wctx, os.Getenv)
	if err != nil {
		rt.entitlementErr = err
		cancel()
	} else if conn != nil {
		rt.entitlementConn = conn
	}
}
