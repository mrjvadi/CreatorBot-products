# VPN bot — ideas taken from RedLinePanel (owner request 2026-12-20)

Owner: «ui ux این رو ببین و همچنین از پنل هاش و نوع اتصال واین چیزا که داره الگو برداری کن» —
https://github.com/CeoRedLine/RedLinePanel (a 3x-ui reseller panel: closed binary core, NO license file →
all rights reserved). **Ideas only, in our own words. Never copy its code, JS bundles, texts or images.**
The ideas below come from its public README/README-fa feature descriptions, studied by the supervisor.

RULE ZERO for every worker: graph first, refresh after. Standard rules/25-code-quality.md, STRICT_LINT,
expand-only migrations, gate ./devstack/check.sh products/vpn. Persian UI, compact; ui-ux-pro-max for UI.

## A. Connection (do first — the owner's real test is on 3x-ui)
1. 3x-ui **API token** auth: Settings → Security → API Token, sent as `Authorization: Bearer …`;
   username/password stays as a fallback. Support the classic API and the newer v3 API (detect).
   Verify against 3x-ui's own current docs/source (web search) and cite.
2. **Web base path** field (e.g. `/FhW9…/`) separate from the host, and a **subscription base URL**
   field (own domain/port) — no guessing from the panel URL.
3. «تست اتصال» button in the panel form: logs in, lists inbounds, and answers in Persian with the
   exact cause (wrong address, TLS, wrong path, wrong token/password, no inbound). Inbound picker from
   the live list instead of typing an id.
4. Panels of reseller products that answer like 3x-ui (e.g. RedLinePanel itself) work through the
   same driver — document this.

## B. Bot UX
1. Expiry/volume reminders (3 days left / 80% used, configurable) carry a «تمدید» button.
2. **Custom plan**: price per GB and per day set by the admin; the user picks GB and days.
3. **Gift purchase**: buy a service for a friend (link/code the friend redeems in the bot).
4. **«وصل نمی‌شم»** helper: checks the user's service (expired? volume? disabled? panel down?) and
   answers with the cause and the fix; otherwise shows per-app setup guides and a support button.
5. **Support inside the bot**: user message → admins; admin replies with Telegram «Reply» and the bot
   relays it back.
6. **Test config**: one free short trial per user, removed automatically a day after it ends.
7. Referral reward (% of the invitee's purchases to the wallet), discount codes, forced channel join,
   broadcast, `/stats` for admins (P2 items, now with this shape).

## C. Branded subscription page
Served by the bot's own web: usage bar, days left, QR, one-tap links per app (v2rayNG, Hiddify, Happ,
Streisand, FlClash…), **Clash/Meta YAML** for Clash apps (`?format=clash` and automatic by User-Agent),
and 3–4 themes with the bot owner's brand name (light, glass, night). Never exposes panel secrets.

## D. Admin panel UX
Getting-started checklist on the dashboard; «?» help next to fields and a searchable help page; live
server status (refresh ~20 s); announcement banner; mobile bottom nav + users as cards; installable
(PWA); FA/EN switch; a set of ready plan templates (e.g. 1–200 GB, 30 days) the admin can import.

## E. Later (P3): resellers
Resellers with credit: charge by real usage (read every minute; at zero credit all their users are
paused and resumed on top-up) or by sale; their own sales bot; daily report; low-credit alerts.
