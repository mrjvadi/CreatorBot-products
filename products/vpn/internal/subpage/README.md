# subpage — the branded subscription page and feed (package W2)

One public URL per service: `https://<instance public URL>/s/<token>`.

- A **browser** gets the branded page (brand, logo, looks, usage bar, days left, QR, copy, per-app steps with
  «add to app» deep links, support link; Persian/English, Jalali dates). `?lang=fa|en`.
- The page also lists the **configs themselves** (name, protocol, copy, copy all): the same list the feed gives, after
  our hosts and replacement address. Switch `sub_page_configs` (child of `sub_page`, on by default). A panel that
  does not answer within 5 s costs only the list; the page still opens.
- An **app** (known client User-Agent, or any non-browser) gets the **feed** on the same URL: the panel's
  subscription for the service, plus `Subscription-Userinfo` (from our own numbers), `Profile-Title`
  (`base64:` UTF-8), `Profile-Update-Interval` (6 h), `Profile-Web-Page-URL`, `Support-Url`.
- `?format=clash` (or a Clash-family User-Agent: clash, mihomo, flclash, stash) gives a Clash/Meta YAML profile
  built from the share links (vless, vmess, trojan, ss). Links of another protocol or an inexpressible transport
  (xhttp, hysteria2, tuic, ss with a plugin…) are skipped and counted. A panel that already serves Clash YAML is
  passed through. `/s/<token>/feed` is the same feed, never the page. `/s/<token>/logo` is the brand logo.
- The panel is fetched server-side with a fixed neutral User-Agent (a panel answers a browser with its own HTML),
  30 s cache per service and address (16 MB in total), 4 MB cap per body, ≤3 redirects **to the same host only**
  (a panel cannot send us to another internal address). A self-signed certificate is accepted only when the
  owner ticked it for that panel and the link is on that panel's host. An HTML answer or a relative link is
  treated as «panel did not answer» (503), never passed on. Its address and credentials never reach a reply,
  header or log.

## Token

24 random bytes, URL-safe base64 (32 chars), column `services.sub_token` (migration 0004), unique per instance.
Made lazily the first time an admin opens the service. Replaced by «new page link» in the service detail and by
«new sub link» (`revoke_sub`), so both links die together. Unknown, malformed, replaced and removed all answer the
**same** bare 404; a store outage answers 503 (never 404).

## Platform exposure — decision

The platform **already has** the public path: `PRODUCT_PUBLIC_ADDR` (agentmanager gives every instance `:8082`) is
what `edged` proxies to by Host (`edge/DESIGN.md §۴, §۸`), and `PRODUCT_PUBLIC_URL` is the canonical base for every
link a product hands out. vpnd serves this handler there via the new `run.Process.Public` (kit). Paneld is not
involved (it only proxies the admin port).

Feature flag: **`VPN_SUBPAGE=1`** in `vpn.env` — and `PRODUCT_PUBLIC_ADDR` + `PRODUCT_PUBLIC_URL` must be set by the
platform; any one missing = nothing is served and the panel shows no links (the designer still works).

What the platform side needs: (1) creator provisions the instance's public URL/subdomain (edge ADR-001, already
designed); (2) `edged` running; (3) `VPN_SUBPAGE=1` in the product env. Nothing else.

Rate limiting is in-process (`products/kit/ratelimit`, token bucket per client IP: burst 40, 2/s; unknown paths/tokens: burst 8, 1 per 5 s,
then 429). An IPv6 client is counted by its /64. The client IP is the **last** `X-Forwarded-For` entry (edged writes its own). Per replica; the vpn
product is single-replica per instance today.

## Admin side (panel API, `internal/web/api_subpage.go`)

`GET/PUT /api/subpage` (settings perm), `GET/PUT/DELETE /api/subpage/logo` (raw body upload, ≤300 KB, PNG/JPEG/WebP by
content, decoded and re-encoded to PNG ≤256 px), `POST /api/subpage/preview` (the real renderer on a draft, nothing
saved), `GET /api/services/{id}` carries `page_url`, `GET /api/services/{id}/page-qr`,
`POST /api/services/{id}/page-token` (users perm).

## Sources (import schemes, 2026-12-20)

- Hiddify: `hiddify://install-sub?url=<enc>#name` documented by the HiddifyNG wiki
  (<https://github.com/hiddify/HiddifyNG/wiki>); the page uses `hiddify://import/<url>#name` — **not confirmed
  from a primary source**, keep the copy-link fallback in the steps. The wiki also documents the response headers
  `profile-title` (base64 allowed), `profile-update-interval`, `subscription-userinfo`, `support-url`,
  `profile-web-page-url`.
- v2rayNG: `v2rayng://install-sub/?url=<enc>#name` (newer form, ≥1.8.28; third-party docs).
- Happ `happ://add/<url>`, Streisand `streisand://import/<url>#name`, Shadowrocket `sub://<base64(url)>#name`,
  FlClash/Clash Verge `clash://install-config?url=<enc>&name=<enc>`
  (<https://deepwiki.com/sm1ky/marzban-docs/5.2-url-schemes-and-deep-linking>, an AI-generated summary — verify
  against each app's docs when touching them; <https://instagit.com/clash-verge-rev/clash-verge-rev/handling-deep-link-urls-clash-clash-verge-in-clash-verge-rev/>).
- Clash/Meta profile keys follow the mihomo documentation (proxies, proxy-groups, `ws-opts`, `grpc-opts`,
  `h2-opts`, `reality-opts`, `client-fingerprint`).

The page's steps are our own wording. Never open or copy mirzabot / RedLinePanel.
