# Customer web app (Telegram Mini App) for the VPN bot

Owner's words (2026-12-27): «ی پنل وب ویو هم برای ربات vpn اضافه کن برای کاربران که خرید و اشتراکشون و این ها رو ببینن».
Reference: `RESEARCH-AMOBOT.md` (amo-bot, MIT). Code copied from it keeps a comment with its origin and licence,
and the licence text goes in `products/vpn/webapp/NOTICE.md`.

## Shape
- Served by `vpnd` on the PUBLIC address (`run.Process.Public`) under `/app/`: static files and `/app/api/*`.
  Same mux as `/s/…` and `/api/v1/`. Never on the admin port, never sharing a cookie with it.
- New front-end `products/vpn/webapp/` (React, vite, own bundle, built into `internal/webapp/dist`).
  It uses webkit's tokens, UI parts and i18n; it does not import the admin panel's pages.
- New Go package `internal/webapp` (HTTP only; rules stay in `sales`, `store`, `delivery`).
- Shared by later bots, so written once: `products/kit/miniapp` = verification of Telegram's launch data,
  the session token, `Guard`. No VPN word in it.
- The edge lets through a closed list (`edge/internal/proxy/subonly.go`, applied by `edged`): add
  `GET|HEAD /app/` + its static files, `GET|POST /app/api/<listed names>`. Body limit 6 MB on the receipt,
  64 KB elsewhere. Everything else stays 404. Rename the function to what it now means, keep its tests, add new ones.
- Switch `web_app` (group users), default ON, help text; off = `/app/` is 404, no button in the bot. It needs a
  public address: without `PRODUCT_PUBLIC_URL` the button is not offered. Coverage test like the other switches.
- Entry: an inline `web_app` button in the bot's start menu (a normal product button of the menu screen, so
  the owner can move, rename and remove it) and the chat menu button (`setChatMenuButton`; put back to default
  when the switch is off). Never a reply-keyboard button: Telegram gives no user there.

## Sign-in and safety
- The page sends `Telegram.WebApp.initData` once to `POST /app/api/session`. The server checks: HMAC-SHA256
  (secret = HMAC(key "WebAppData", bot token)), constant time; `auth_date` ≤ 1 h old, ≤ 1 min in the future;
  exactly one `user`; not a bot. Duplicated fields = refused. It answers a session token (random 32 bytes or
  signed, 2 h, in memory of the page only, sent as `Authorization: Bearer`). No cookies, so no CSRF.
  `initData`, tokens and links are never logged.
- Every request: customer exists or is made as `/start` does; blocked = 403 `blocked`; the forced-join wall as
  the bot applies it (scope all / only buying) = 403 `join` with the channels; use the SAME functions as the bot.
- Ownership of every service, order and payment is checked on the server by the session's user; another's id = 404.
- Limits per address before sign-in and per user after it (`kit/ratelimit`); amounts and prices never come from the page.
- Money: every start carries `key` (client-made UUID, one per attempt, kept until a definite answer); a repeat
  returns the same order. Namespace it (`app:<user>:<key>`) so it cannot meet the bot's keys.
- Headers: CSP `default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:;
  font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors https://web.telegram.org
  https://*.telegram.org`; `nosniff`; `Referrer-Policy: no-referrer`; API `no-store`; hashed files `immutable`.
- Telegram's script is bundled as our own small bridge (no request to telegram.org: blocked in Iran).
- Opened outside Telegram: one screen that says to open it from the bot, with the bot's link.

## API (`/app/api`, JSON, errors `{ "error": code, "message": text in the bot's language }`)
| route | does |
|---|---|
| POST session | in `{init_data}`; out `{token, expires_at, me, bot:{username,title}, lang, features, currency_label}` |
| GET home | wallet balances, active services (short), waiting orders, announcement, `trial` offered |
| GET services · GET services/{id} | list / card: title, status, used and total bytes, percent, expires_at, days_left, trial, `actions` allowed (connect, renew, volume, days, move) |
| GET services/{id}/connect | subscription link, configs `[ {name, link} ]`, apps with deep links; the same rules as the bot (`delivery`): with a domain the link, without it the configs |
| GET catalog | locations with their products, the custom plan's bounds and prices, discounts switch |
| POST orders | `{key, kind: buy·custom·renew·volume·days·move·topup, …ids or amounts}` → order |
| GET orders · GET orders/{id} | tracking code, title, amount, discount, status, `methods {wallet, card, stars}`, payment state |
| POST orders/{id}/code | discount code |
| POST orders/{id}/pay | `{method: wallet·card·stars}` → wallet: the result; card: number, holder, amount, payment id; stars: `invoice_url` (createInvoiceLink, for `openInvoice`) |
| POST payments/{id}/receipt | one jpeg/png/webp ≤ 5 MB, type by content; the bot posts it to the customer's own chat to get the file id, then `SubmitReceipt`; same duplicate rule |
| POST orders/{id}/cancel | as the bot |
| GET wallet | balances and ledger (paged by `before`) |
| POST trial | as `GiveTrial` |
Never sent: row numbers in the text a customer reads (use the tracking code), panel names, panel addresses, or
an internal error's words. Lists are never null.

## Pages (Persian RTL first, then the bot's other languages; 360–430 px first)
Bottom tabs: Home · Services · Buy · Wallet. Orders open from Home and Wallet.
1. Home: balance with «شارژ», nearest-to-end service with its ring, waiting order (continue), announcement, trial.
2. Services → card: usage ring, days left, Connect (link copy, QR, config list, app buttons), renew, extra, move.
3. Buy: location → plan (or custom with sliders AND number fields) → summary, discount code → payment.
4. Payment: wallet / card (number copy, holder, exact amount copy, receipt with preview) / Stars. Then a result
   page that follows the order until it is done, with the tracking code.
5. Wallet: balance, top-up, ledger. Orders list with state.
Theme from `--tg-theme-*` with fallback, dark and light; safe areas; Telegram BackButton; one main action per
page; skeletons, empty and error states with a retry; 44 px targets; `prefers-reduced-motion`; no horizontal
scroll at 360; Latin digits. App links open through a tested list of schemes only.

## Done means
Go tests: launch data (valid, changed, old, duplicated field, other bot's token), another user's ids on every
route, blocked, wall, switch off, repeated key, receipt types and sizes, edge list. Front-end: typecheck, i18n check,
build, screenshots at 390 light/dark with realistic Persian data. `./devstack/check.sh products/vpn edge` green.
