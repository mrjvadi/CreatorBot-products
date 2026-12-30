# W4 — security & operations

## Sign-in: no password, no TOTP here (owner decision)
The panel is opened only through the platform: the main panel signs a short-lived identity
(`panel/v1`), `panelapi.Gate` verifies it and the `admins` table decides. This product has no
password, session or login page, so «change password» and «two-step login» do not belong here.
Adding them would be a second login beside the platform's. If the owner wants two-step login it
belongs in the main panel's sign-in, for every product at once.

## Rules and required tests
1. **Read-only admins.** `admins.read_only` is a restriction, not a permission: such an admin sees
   what their permissions show and changes nothing. Enforced in one place for every non-GET route
   and in the bot's receipt buttons. The owner is never read-only. Backup and API tokens writes are
   not reachable. Test: every registered route, as a read-only admin with all permissions.
2. **API tokens** (`vpn_…`, 256 bits, shown once, SHA-256 stored). Scope = chosen permissions
   (never `admins`), optional read-only, expiry; effective rights = token ∩ creator's current
   rights (creator removed or narrowed → the token narrows; creator read-only → token read-only).
   Created/revoked by an admin with `admins`; nobody grants more than they hold. Served at
   `/api/v1/…` on the public listener, only with `VPN_PUBLIC_API=1`, only an explicit route list
   (no admins, tokens, backup, settings, panel writes). Rate limit per token, stricter per address
   for bad tokens. Tests: hash only, expiry, revoke, scope, read-only, unlisted route, limit,
   two tenants.
3. **Backup**: owner only. An `age` passphrase file (gzip JSON). Explicit table/column allow-list;
   never panel credentials or addresses, subscription links or page tokens, stock configs, token
   hashes, the passphrase. Passphrase (≥10) stored sealed. Automatic send to the owner's chat every
   N hours (0 = off), claimed atomically; a failure is recorded and retried after 15 min. No
   restore. scrypt work factor 15, streamed, one at a time, ≤16 MB; an attempt that
   never finished backs off (1 h, 1 day) and stops after three. Tests: seeded secrets are absent, wrong passphrase fails, every tenant table is listed
   or excluded with a reason, concurrent claim sends once.
4. **Replacement address** per panel (`link_host`, optional `link_from`, default the panel's own
   host). Only matching addresses change; TLS name and Host header keep the original name. Applied
   when a link is shown (bot, web, page/feed/Clash), never stored. Tests: each protocol, other
   hosts untouched, bot + web + feed.
5. **Link sharing**: setting `share_ip_limit` (0 = off). Only panels with `ConnectedIPs` (3x-ui),
   only services active in the last hour. One alert per service per 24 h to admins who manage
   users; nothing is ever disabled.
6. **Live status**: `/api/monitor` (stats). Server cache 20 s, one refresh in flight; the page polls
   every 20 s only while visible. Test: many readers, one panel call.
7. **Announcement**: text, on/off, optional end; bot main menu and subscription page. Plain text.
8. **Checklist**: computed from rows (panel, location, product, payment method, a fulfilled order);
   hidden when complete. Help «?» and a searchable help page.

## What a customer is given (owner rule)
With a domain, a subscription link on it; without a domain, the configs themselves. One function decides
(`internal/delivery`, `Decide`), used by the bot (delivery, «اتصال و QR», service card), the web panel's
service view/QR and the page feed. In order: (1) the instance's own page link, when `PRODUCT_PUBLIC_URL`
is a domain and `VPN_SUBPAGE=1` (apps get the feed from the same URL); (2) the panel's subscription link
when its host, after the replacement address, is a domain; (3) every config as copyable text (QR of the
first, or of each when at most three), from the driver or the decoded subscription feed; only when none can
be had, a subscription link by IP. Nothing at all: the «not ready» message and the admins' alert.
Stored links are judged when shown; the database is not rewritten.

## Own domain for the subscription page: what exists
Built (platform, not this product):
- creator keeps default and custom domains (`creator/migrations/0007_domains.sql`), checks CNAME/A and TXT
  (`creator/internal/domains`), answers `edged`'s certificate and route questions, and reconfigures the
  instance with the new `PRODUCT_PUBLIC_URL` (`service.go` `PushReconfigures`).
- the customer adds, verifies and picks the main domain in the panel (`panel/internal/hub/domains.go`).
- `edged` obtains TLS on demand and proxies to the instance's public port.
- agentmanager sets `PRODUCT_PUBLIC_ADDR`/`_URL` (`agent.go`, `reconfigure.go`).
- this product sends the page link as soon as the two conditions above hold.

Missing before it works end to end:
- production runs no `edged` and no `BOTS_DOMAIN`, so domains are off (`devstack/deploy-prod/docker-compose.yml`).
- `VPN_SUBPAGE=1` must be in the server's `vpn.env`; it is per server, not per bot or plan, and a running
  instance reads it on upgrade or new provision, not on a domain reconfigure.
- the edge reaches an instance by container name, so it must share a Docker network with it: one server only.
