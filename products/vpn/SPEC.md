# ربات فروش VPN (`products/vpn`) — spec (owner request 2026-12-19)

Owner: «این سرویس جدید vpn هست … این پروژه رو میخوام با گو برام بسازی و بهترین و بهینه ترین حالت بیرون بیاری» —
reference: https://github.com/mahdiMGF2/mirzabot (PHP).

## 0. License — clean-room only
mirzabot is **AGPL-3.0 with extra attribution terms**. Translating or copying its code, texts or
database layout would make our product a derivative work that must be published under AGPL. So:
**feature list only**. Never open, paste or port mirzabot source into this module; write our own
design and Persian texts. Our own old code may be reused: `CreatorBotV3/shared/pkg/ports/vpn_panel.go`
and `CreatorBotV3/shared/pkg/adapters/{marzban,marzneshin,hiddify,xui,zarinpal,nowpayments}`.

## 1. What it is
A customer product like `products/uploader`: one rented bot per customer that sells VPN
subscriptions from the customer's own panels, creates configs automatically and manages them.
Runs as `inst-*` under agentd, built on `products/kit` (run, panelapi, pgstore+RLS, migrate,
secretbox, admins, notify, schedule) and `platform-sdk-go/tg`. Web panel at `/bots/<id>/` with
`products/webkit`. Persian first; English later.

RULE ZERO for every worker: graph first
(`cd rewrite-graph && export PATH=$HOME/.local/bin:$PATH && graphify query|explain|path`), refresh after
changes. Standard `rules/25-code-quality.md`; module goes in STRICT_LINT; migrations expand-only; gate
`./devstack/check.sh products/vpn`. Mirror `products/member` / `products/promo` structure.

## 2. Phases (each phase green and reviewed before the next)
**P1 core (MVP)**
- Panel drivers behind one interface (port the old `VPNPanel`): Marzban, Marzneshin, 3x-ui (Sanaei),
  Hiddify, Pasarguard (owner added 2026-12-19; a Marzban-family API — check its current docs); manual stock (admin pastes ready configs). Credentials encrypted with secretbox. Health
  check per panel; a dead panel is never sold.
- Catalog: locations (panel + inbounds/protocols), categories, products = (volume GB, days,
  price, location set, user limit), optional unlimited volume.
- Purchase: choose location → product → pay → config created on the panel with a unique username
  pattern → user gets subscription link + QR + per-protocol links. Idempotent (a retry never creates
  two accounts); a panel error refunds to the wallet automatically.
- Payments: wallet (top-up + pay from balance, ledger, never negative), card-to-card with receipt
  photo + admin approve/reject that edits the messages, Telegram Stars. (Reuse the uploader patterns
  — move shared parts into products/kit, do not copy.)
- «سرویس‌های من»: status (used/total, days left), renew, extra volume, extra days, get links/QR
  again, change location (moves to another panel, old one removed).
- Jobs: sync usage from panels, expiry/volume reminders (e.g. 3 days / 85%), disable expired,
  remove after a grace period (settings).
- Admin web panel: dashboard, panels, locations, products, orders, users (wallet adjust audited),
  payments queue, texts, settings.
**P2 growth**: trial accounts (one per user), on-hold (starts on first connect), discount and gift
codes, referral reward + cashback, bulk purchase, manual sale by admin, forced channel join (via the
platform member bot), phone verification.
**P3 more**: online gateways (Zarinpal, NOWPayments, others), more panels (WireGuard
dashboards, MikroTik), reseller accounts, lottery, Telegram Mini App, backups to Telegram, reports
channel.

## 3. Rules that need tests (P1)
V1 never sell on a panel that failed its last health check; V2 one payment → at most one config
(idempotency key); V3 panel failure after payment → full wallet refund + admin notice; V4 wallet never
negative under concurrency; V5 renew/extra on a disabled/expired service re-enables it; V6 usage sync
never shrinks a limit the user paid for; V7 panel secrets never leave the server (not in API replies,
logs or backups in clear); V8 usernames unique per panel, safe charset; V9 every admin money action is
audited.
