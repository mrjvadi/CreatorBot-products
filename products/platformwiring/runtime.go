package platformwiring

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/plantype"
	"github.com/mrjvadi/products/platformwiring/daftar"
)

// EnvInstanceSeed carries this instance's Ed25519 seed (64 hex chars),
// sealed by provisioning like the bot token (C-SIGN, LAW-SIGN-01). No
// shared secret exists. Without it events are unsigned and must never
// settle ads money.
const EnvInstanceSeed = "PRODUCT_INSTANCE_SEED"

// EnvDaftarPath is where this instance's daftarخانه file lives.
const EnvDaftarPath = "DAFTAR_PATH"

// Runtime is the wiring actually constructed at startup (C-WIRE): catalog
// validated, identity from the credential, entitlement gate fail-closed,
// daftarخانه open. Every product bot builds it before serving.
type Runtime struct {
	Product  string
	Instance string
	Identity *Identity
	Gate     *Gate
	Daftar   *daftar.Registry
	Paid     bool

	entitlement       *plantype.Resolver
	entitlementErr    error
	entitlementCancel context.CancelFunc
	entitlementConn   interface{ Close() }
}

// Start builds the runtime from the instance credential (product/v1 env),
// never from a client field.
func Start(product string, catalog CatalogEntry, instance string, free bool, subscription, dataDir string, log *slog.Logger) (*Runtime, error) {
	if instance == "" || product == "" {
		return nil, errors.New("platformwiring: product and instance from credential are required")
	}
	if err := catalog.Validate(); err != nil {
		return nil, fmt.Errorf("platformwiring: catalog seed: %w", err)
	}
	rt := &Runtime{Product: product, Instance: instance, Paid: !free && subscription != ""}
	rt.Gate = &Gate{Source: entitlementSource{rt: rt, subscription: subscription}}
	if raw := strings.TrimSpace(os.Getenv(EnvInstanceSeed)); raw != "" {
		seed, err := hex.DecodeString(raw)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("platformwiring: %s must be %d hex chars", EnvInstanceSeed, ed25519.SeedSize*2)
		}
		id, err := IdentityFromSeed(instance, product, seed)
		if err != nil {
			return nil, err
		}
		rt.Identity = id
	} else {
		log.Warn("wiring: no instance seed: events will be unsigned and must not settle ads money (C-SIGN)", "product", product)
	}
	path := strings.TrimSpace(os.Getenv(EnvDaftarPath))
	if path == "" && dataDir != "" {
		path = dataDir + "/daftar.log"
	}
	if path != "" {
		reg, err := daftar.Open(path)
		if err != nil {
			return nil, fmt.Errorf("platformwiring: daftar: %w", err)
		}
		rt.Daftar = reg
		seq, head := reg.Head()
		log.Info("daftar registry wired", "product", product, "seq", seq, "head", head)
	} else {
		log.Warn("wiring: no daftar path (DAFTAR_PATH or PRODUCT_DATA_DIR): actions are not registered (LAW-DAFTAR-01)", "product", product)
	}
	log.Info("platform wiring started", "product", product, "instance", instance,
		"price_set", catalog.PriceSet, "paid", rt.Paid, "signed_events", rt.Identity != nil,
		"subjects", strings.Join(catalog.Subjects, ","))
	if !catalog.PriceSet {
		log.Warn("wiring: PriceSet=false: not sale-ready until the owner sets a price (C-PRICE)", "product", product)
	}
	rt.startEntitlement(context.Background())
	if rt.entitlementErr != nil {
		log.Warn("entitlement watch not started, plan fail-closed free", "error", rt.entitlementErr)
	}
	rt.Record("instance.start", instance, "product="+product)
	return rt, nil
}

type entitlementSource struct {
	rt           *Runtime
	subscription string
}

func (s entitlementSource) Subscription(_ context.Context, instanceID, product string) (Subscription, error) {
	if instanceID != s.rt.Instance || product != s.rt.Product {
		return Subscription{}, errors.New("platformwiring: entitlement asked for another instance")
	}
	// Live signed entitlement only; the startup free/subscription flags
	// never prove paid (dynamic entitlement law).
	if s.rt.Plan() != "paid" {
		return Subscription{InstanceID: instanceID, Product: product}, nil
	}
	return Subscription{InstanceID: instanceID, Product: product, Plan: "paid",
		PaidUntil: s.rt.entitlement.ExpiresAt()}, nil
}

// PaidNow is the fail-closed entitlement answer.
func (rt *Runtime) PaidNow(ctx context.Context) bool {
	return rt.Gate.Paid(ctx, rt.Instance, rt.Product, time.Now())
}

// Record appends one action to the daftarخانه (no secrets).
func (rt *Runtime) Record(action, subject, detail string) {
	if rt == nil || rt.Daftar == nil {
		return
	}
	_, _ = rt.Daftar.Append(rt.Product+":"+rt.Instance, action, subject, detail)
}

// Close releases the registry and stops the entitlement watch.
func (rt *Runtime) Close() {
	if rt == nil {
		return
	}
	if rt.entitlementCancel != nil {
		rt.entitlementCancel()
	}
	if rt.entitlementConn != nil {
		rt.entitlementConn.Close()
	}
	if rt.Daftar != nil {
		_ = rt.Daftar.Close()
	}
}
