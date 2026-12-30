# VPN bot web panel v2 (owner 2026-12-20: «وبی که نوشتی خیلی کم داره … ببین وبش چقدر چیزایی زیاد داره»)

Reference studied by the supervisor (feature inventory only, from page names and UI labels of the
RedLinePanel binary — closed, no license): never copy its code, texts, styles or images; everything
below is our own design and wording. Reseller features stay in P3 (SPEC-REDLINE-IDEAS.md §E).

RULE ZERO for every worker: graph first, refresh after. rules/25-code-quality.md, STRICT_LINT,
expand-only migrations, shared code in products/kit + products/webkit, ui-ux-pro-max before UI,
Persian + English, compact, Persian (Jalali) dates and digits, screenshots light/dark × desktop/mobile
with products/vpn/web/dev harness, mobile scrollWidth = 390. Gate ./devstack/check.sh products/vpn.

## W1 — Users & services power tools (first)
- Users list: filters (active, expired, out of data, ending soon (≤3 days or ≥80%), disabled, online
  now, never connected), search by id/name/note, sort, paging; cards on mobile.
- Bulk: select all/some → enable, disable, add GB, add days, delete, message (bot), with a preview
  count and one audit line per item.
- Service detail: used / cap bar, days left, created, last seen / online now (from panel when it
  reports it), connected IPs + clear IPs and device limit (where the panel supports it), «تمدید با
  پلن», add GB, add days, reduce GB, reset usage, start-on-first-connection (on-hold) toggle on create,
  new sub link (revoke old), copy link + QR, enable/disable, delete (with «also on panel»), notes.
- Activity history per user/service (who did what, when) from the audit log.
- Import users from CSV/JSON (preview, then apply) and export CSV.

## W2 — Branded subscription page
Public page per service (token in URL, no login): brand name, logo upload, colors or 3–4 ready
looks (light, glass, night, own colors) with live preview in the panel; usage bar, days left, QR,
copy link, per-app «how to connect» steps (v2rayNG, Hiddify, Happ, Streisand, FlClash/Clash Verge,
Shadowrocket), support link; Clash/Meta YAML via `?format=clash` and by User-Agent; standard
`Subscription-Userinfo` header. Never shows panel secrets.

## W3 — Sales settings in the web
Plans & prices (ready templates 1–200 GB / 30 d to import; custom plan price per GB and per day),
categories as shown in the bot, discount codes (percent/amount, max uses, expiry), free trial
(on/off, size, hours, tests per person, auto-delete a day after), card-to-card details, bot orders
queue, bot members list, broadcast to customers (preview, throttled, progress), referral earnings.

## W4 — Security & operations
Change password, two-step login (TOTP) for panel admins, operators with permissions incl. read-only,
API tokens (create/revoke, guide page), automatic backup to Telegram every N hours + manual
download, own domain for the sub page (instructions + verify), replacement server address in
links, link-sharing alerts (too many IPs on one sub), live server status page (~20 s), announcement
banner, getting-started checklist, searchable help with «?» next to fields, light/dark, FA/EN.
