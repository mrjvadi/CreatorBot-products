package platformwiring

// Group A/B runtime wiring (queued full cycle part 5, 2026-12-31).
//
// The nine newer product bots (group A: channel-post, paid-subscription,
// giveaway, shop-support, anonymous-chat; group B: ai-credit,
// digital-shop, downloader, music-bot) wire into the platform through
// this one shared file (LAW-BOTADMIN-01 shared-file rule): catalog seed
// with PriceSet=false until the owner sets real prices
// (LAW-SUBSCRIPTION-01), per-instance identity and fail-closed dynamic
// entitlement via Start, the production Postgres store contract
// (LAW-TENANT-01: instance_id from the credential, forced RLS keyed on
// the app.instance_id GUC, app role without BYPASSRLS), and the standard
// Telegram bot admin panel shape (LAW-BOTADMIN-01). No per-bot payment
// exists here; sales stay in kit/payments and botpay (LAW-PAY-01).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/pgstore"
)

// GroupABEntry is one group A/B bot's shared wiring declaration. Only the
// bot-specific part (slug, names, capabilities, panel extras) lives here;
// every mechanism is the shared one.
type GroupABEntry struct {
	Slug         string
	Group        string // "A" or "B"
	NameFA       string
	NameEN       string
	Capabilities []string
	// PanelExtras are the small per-bot admin panel additions on top of
	// the standard sections; they never replace a standard section.
	PanelExtras []string
	// ModuleOnly marks a capability that only runs inside a host bot
	// and is never sold standalone (anonymous inbox).
	ModuleOnly bool
	HostSlugs  []string
}

var groupAB = []GroupABEntry{
	{Slug: "channel-post", Group: "A", NameFA: "مدیریت کانال و پست", NameEN: "Channel Post Manager",
		Capabilities: []string{"scheduled-posts", "channel-connect", "anonymous-inbox"},
		PanelExtras:  []string{"channels", "schedule"}},
	{Slug: "paid-subscription", Group: "A", NameFA: "اشتراک کانال خصوصی", NameEN: "Paid Channel Subscription",
		Capabilities: []string{"private-channel-plans", "member-expiry"},
		PanelExtras:  []string{"plans", "members"}},
	{Slug: "giveaway", Group: "A", NameFA: "قرعه‌کشی و مسابقه دعوت", NameEN: "Giveaway and Invite Contest",
		Capabilities: []string{"auditable-draw", "invite-contest"},
		PanelExtras:  []string{"campaigns", "draw-audit"}},
	{Slug: "shop-support", Group: "A", NameFA: "فروشگاه و پشتیبانی", NameEN: "Shop and Support",
		Capabilities: []string{"catalog", "orders", "support-tickets"},
		PanelExtras:  []string{"catalog", "orders", "tickets"}},
	{Slug: "anonymous-chat", Group: "A", NameFA: "صندوق پیام ناشناس", NameEN: "Anonymous Inbox",
		Capabilities: []string{"anonymous-inbox-module"},
		PanelExtras:  []string{"inbox"}, ModuleOnly: true,
		HostSlugs: []string{"channel-post", "shop-support"}},
	{Slug: "ai-credit", Group: "B", NameFA: "ربات هوش مصنوعی اعتباری", NameEN: "AI Credit Bot",
		Capabilities: []string{"ai-credit-plans", "usage-ledger"},
		PanelExtras:  []string{"credit-plans", "usage"}},
	{Slug: "digital-shop", Group: "B", NameFA: "فروشگاه کالای دیجیتال", NameEN: "Digital Shop",
		Capabilities: []string{"digital-catalog", "auto-delivery"},
		PanelExtras:  []string{"catalog", "orders"}},
	{Slug: "downloader", Group: "B", NameFA: "ربات دانلودر", NameEN: "Downloader Bot",
		Capabilities: []string{"public-media-download", "quota"},
		PanelExtras:  []string{"quota", "cache"}},
	{Slug: "music-bot", Group: "B", NameFA: "ربات موسیقی", NameEN: "Music Bot",
		Capabilities: []string{"central-archive", "private-archive", "voice-search"},
		PanelExtras:  []string{"archive", "private-archive"}},
	{Slug: "pvme", Group: "PVME", NameFA: "پی‌وی من", NameEN: "PVME",
		Capabilities: []string{"private-chat-relay", "miniapp-owner-console"},
		PanelExtras:  []string{"inbox", "broadcast"}},
}

// GroupABEntries returns the nine declarations, group A then group B.
func GroupABEntries() []GroupABEntry {
	out := make([]GroupABEntry, len(groupAB))
	copy(out, groupAB)
	return out
}

// GroupABEntryFor looks one bot up by slug; unknown slugs are refused so a
// typo can never wire a bot under another product's identity.
func GroupABEntryFor(slug string) (GroupABEntry, error) {
	for _, e := range groupAB {
		if e.Slug == slug {
			return e, nil
		}
	}
	return GroupABEntry{}, fmt.Errorf("platformwiring: %q is not a group A/B bot", slug)
}

// Catalog is the creator-contract seed for one group A/B bot. PriceSet is
// always false here: real prices are the owner's decision, and until then
// nothing may be sold as priced (LAW-SUBSCRIPTION-01).
func (e GroupABEntry) Catalog() CatalogEntry {
	return CatalogEntry{
		Slug:         e.Slug,
		NameFA:       e.NameFA,
		NameEN:       e.NameEN,
		Capabilities: append([]string(nil), e.Capabilities...),
		Subjects: []string{
			"svc.v1.creator.catalog",
			"svc.v1." + strings.ReplaceAll(e.Slug, "-", "") + ".instance",
			"evt.v1.sponsor.view",
			"evt.v1.sponsor.membership",
		},
		PriceSet:   false,
		Sellable:   false,
		ModuleOnly: e.ModuleOnly,
		HostSlugs:  append([]string(nil), e.HostSlugs...),
	}
}

// StartGroupAB builds the shared runtime for one group A/B bot from its
// instance credential. instance must come from provisioning (env), never
// from a client field; free/subscription are bootstrap hints only, the
// live signed entitlement decides the plan (dynamic entitlement law).
func StartGroupAB(slug, instance, dataDir string, log *slog.Logger) (*Runtime, error) {
	e, err := GroupABEntryFor(slug)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	return Start(e.Slug, e.Catalog(), instance, true, "", dataDir, log)
}

// StartBot is the one-line startup every transferred bot uses: shared
// runtime from the instance credential, data dir from the environment.
func StartBot(slug, instance string) (*Runtime, error) {
	return StartGroupAB(slug, instance, os.Getenv("PRODUCT_DATA_DIR"), slog.Default())
}

// ---- production store contract ----

// EnvDatabaseURL is the production Postgres DSN (app role, no BYPASSRLS).
const EnvDatabaseURL = "DATABASE_URL"

// EnvStoreMode selects the store: "production" (Postgres + forced RLS) or
// "fake" (explicit local demo with fake data). Anything else refuses.
const EnvStoreMode = "STORE_MODE"

// StoreContract is the production store shape every group A/B bot shares:
// one tenant setting, forced RLS on every tenant table, composite
// (instance_id, id) keys, and the contract table below present in each
// bot's migrations so two-tenant isolation is testable everywhere.
type StoreContract struct {
	Slug          string
	Setting       string // GUC the RLS policies read
	IdentityFunc  string // SQL function returning the GUC
	ContractTable string
}

// StoreContractFor returns the shared contract for one bot.
func StoreContractFor(slug string) (StoreContract, error) {
	if _, err := GroupABEntryFor(slug); err != nil {
		return StoreContract{}, err
	}
	return StoreContract{
		Slug:          slug,
		Setting:       "app.instance_id",
		IdentityFunc:  "app_current_instance()",
		ContractTable: "app_instance_state",
	}, nil
}

// Tenant is the pgstore tenant spec for one instance of this bot.
func (c StoreContract) Tenant(instance string) pgstore.Tenant {
	return pgstore.Tenant{Setting: c.Setting, IdentityFunc: c.IdentityFunc, ID: instance}
}

var (
	ErrStoreMode  = errors.New("platformwiring: STORE_MODE must be production or fake (fail-closed)")
	ErrNoDatabase = errors.New("platformwiring: production store requires DATABASE_URL (fail-closed, no silent in-memory fallback)")
	ErrNoInstance = errors.New("platformwiring: instance id from credential is required for the production store")
)

// OpenProductionStore opens the bot's Postgres pool as its instance and
// verifies the database sees the same identity (pgstore.Open). In fake
// mode it returns (nil, nil): the caller uses its explicit local fake
// store and must never claim production isolation.
func OpenProductionStore(ctx context.Context, slug, instance string, getenv func(string) string) (*pgxpool.Pool, error) {
	c, err := StoreContractFor(slug)
	if err != nil {
		return nil, err
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	switch strings.TrimSpace(getenv(EnvStoreMode)) {
	case "fake":
		return nil, nil
	case "production":
	default:
		return nil, ErrStoreMode
	}
	if instance == "" {
		return nil, ErrNoInstance
	}
	dsn := strings.TrimSpace(getenv(EnvDatabaseURL))
	if dsn == "" {
		return nil, ErrNoDatabase
	}
	return pgstore.Open(ctx, dsn, c.Tenant(instance))
}

// ContractMigrationSQL is the deterministic DDL every group A/B bot ships
// in its migrations: the identity function plus the contract table with
// ENABLE + FORCE RLS and USING/WITH CHECK on instance_id. A connection
// without the GUC sees zero rows (missing_ok), never another tenant's.
func ContractMigrationSQL() string {
	return `-- platform contract (platformwiring group A/B): forced RLS tenant table.
CREATE OR REPLACE FUNCTION app_current_instance() RETURNS text
  LANGUAGE sql STABLE AS $$ SELECT current_setting('app.instance_id', true) $$;
CREATE TABLE IF NOT EXISTS app_instance_state (
  instance_id text NOT NULL,
  id text NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, id)
);
ALTER TABLE app_instance_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_instance_state FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON app_instance_state;
CREATE POLICY tenant_isolation ON app_instance_state
  USING (instance_id = current_setting('app.instance_id', true))
  WITH CHECK (instance_id = current_setting('app.instance_id', true));
`
}

// ---- standard admin panel (LAW-BOTADMIN-01) ----

// StandardAdminSections is the one admin panel shape for every bot:
// dashboard stats, broadcast tools, admin controls. Per-bot extras are
// additions only. Money/destructive/broadcast actions confirm with
// count/amount; navigation edits the same message.
var StandardAdminSections = []string{
	"dashboard",      // user/message/request counts, last error, last 7 days
	"broadcast",      // message, forward, pin/unpin, delete; progress + cancel
	"users",          // list/search, detail, block/unblock, notes/labels
	"reports",        // reports view
	"texts-buttons",  // edit texts, add/edit buttons, fa/en
	"mandatory-join", // channel join settings (free plan lock, shared check)
	"admins",         // role-based admin management
	"settings",       // defaults + preview before save
	"backup-restore", // password-protected, scheduled
	"audit-log",      // admin action audit
}

// AdminPanelSections is the full section list for one bot: standard shape
// plus its small extras, sorted extras appended after the standard part.
func (e GroupABEntry) AdminPanelSections() []string {
	out := append([]string(nil), StandardAdminSections...)
	extras := append([]string(nil), e.PanelExtras...)
	sort.Strings(extras)
	return append(out, extras...)
}

// ValidateAdminPanel refuses a panel missing any standard section, so a
// bot cannot silently ship a thinner admin panel than the standard.
func ValidateAdminPanel(sections []string) error {
	have := map[string]bool{}
	for _, s := range sections {
		have[s] = true
	}
	for _, want := range StandardAdminSections {
		if !have[want] {
			return fmt.Errorf("platformwiring: admin panel missing standard section %q (LAW-BOTADMIN-01)", want)
		}
	}
	return nil
}
