# Customer web app API (`/app/api`)

Owned by the backend (`internal/webapp`). The front-end follows this file.

## General
- JSON in and out. Every call but `POST session` sends `Authorization: Bearer <token>`. No cookies.
- Lists are `[]`, never `null`. Optional objects and times are `null` when absent.
- Times: RFC 3339 UTC. Telegram ids are JSON numbers (below 2^53).
- **Money** is an integer in the currency's own minor units, exactly the number the bot prints
  (for `IRT`: tomans, no decimals), with a `currency` code beside it. Labels: `currency_labels`
  of the session. The page formats the number itself (Latin digits).
- Volumes are bytes. `total_bytes: 0` = unlimited (then `percent` is `null`).
  `expires_at: null` = never ends (then `days_left` is `null`). `days_left` counts whole days, `0` = less than one day or ended.
- Texts (`title`, `label`, `message`, `announcement`, `steps`) are plain text in the user's language. Never HTML.

## Errors
`{"error":"<code>","message":"<text in the user's language>"}`; `join` adds
`"channels":[{"title":"…","url":"https://t.me/…"}]` (may be empty: then only the message).

| status | code | when |
|---|---|---|
| 400 | `bad_request` | malformed body or value |
| 401 | `bad_init_data` | `POST session` only: not valid or too old → tell the user to reopen from the bot |
| 401 | `unauthorized` | token missing, wrong or expired → `POST session` again (once) |
| 403 | `blocked` | the user is blocked |
| 403 | `join` | forced join; show the channels, retry after joining |
| 404 | `not_found` | unknown id (or somebody else's) |
| 404 | `off` | the app is switched off (`/app/` itself answers a small 404 page) |
| 409 | `closed` | the order is no longer open for this action |
| 409 | `duplicate_receipt` | this picture was already used |
| 409 | `start_bot` | the bot cannot write to the user: press Start in the bot |
| 413 | `too_large` | body over the limit (receipt 5 MB, else 64 KB) |
| 415 | `bad_file` | not a jpeg, png or webp picture |
| 422 | `not_sold` `no_stock` `service_ended` `bad_amount` `insufficient` `method_off` `card_off` `stars_off` `invoice_failed` | sale refusals |
| 422 | `code_invalid` `code_used_up` `code_per_user` `code_min_order` `code_not_here` `code_too_many` `discounts_off` | discount code |
| 422 | `trial_off` `trial_used` `trial_failed` | free trial |
| 429 | `rate_limited` | slow down |
| 500 | `server_error` | anything else |

## Shared shapes

Service (`ServiceShort`):
```json
{"id":12,"title":"یک‌ماهه ۳۰ گیگ","location":"آلمان","status":"active","used_bytes":1073741824,
 "total_bytes":32212254720,"percent":3,"expires_at":"2027-01-20T10:00:00Z","days_left":23,"trial":false}
```
`status`: `active` | `disabled` | `expired` | `limited` (volume used up) | `on_hold` (not started).

Order:
```json
{"id":41,"code":"K7M2QF","kind":"buy","title":"خرید یک‌ماهه ۳۰ گیگ","amount":120000,"base_amount":150000,
 "discount":30000,"discount_code":"OFF20","currency":"IRT","status":"pending","service_id":null,
 "created_at":"2026-12-27T09:00:00Z","balance":50000,"code_offered":false,
 "methods":[{"id":"wallet","kind":"wallet","label":"پرداخت از کیف پول","note":""},
            {"id":"card","kind":"card","label":"کارت به کارت","note":""}],
 "payment":{"id":7,"code":"K7M2QF","method":"card","status":"pending","has_receipt":true,"stars":0}}
```
- `kind`: `buy` | `renew` | `extra_volume` | `extra_days` | `move` | `topup`.
- `status`: `pending` (not paid yet) | `paid` (money taken, the service is being made; not final) |
  `fulfilled` (done) | `refunded` (failed, money back in the wallet) | `failed` | `cancelled`.
  Final: `fulfilled` `refunded` `failed` `cancelled`.
- `code` is the tracking code of the latest payment, `""` before there is one.
- `payment` is that latest payment or `null`; its `status`: `pending` | `approved` | `rejected` | `refunded`.
  A card payment that is `pending` with `has_receipt:true` is being checked by the shop;
  `rejected` means: show that and offer to pay again.
- `methods` is the **ordered** list of ways to pay now (`[]` unless `status` is `pending`, or when the
  shop has none: then say payment is not set up). `id` is opaque: send it back as `method_id`.
  `kind`: `wallet` | `card` | `stars` | (later) `crypto`, `gateway`. Show them in this order with `label`;
  `note` is a second line, often `""`. New methods must need no change in the page: act on the answer of
  `pay`. `wallet` is listed only when the balance covers the price; `balance` is there to say when it is
  short. `amount: 0` → the only method is wallet and its label reads «confirm».

## Routes

### POST session
In `{"init_data":"<Telegram.WebApp.initData>"}` → 
```json
{"token":"…","expires_at":"2026-12-27T11:00:00Z",
 "me":{"id":6123456789,"first_name":"سارا","username":"sara"},
 "bot":{"username":"my_vpn_bot","title":"VPN"},
 "lang":"fa","features":{"discounts":true},
 "currency":"IRT","currency_label":"تومان","currency_labels":{"IRT":"تومان","XTR":"ستاره"}}
```
`dir` is rtl for `fa`. The token lasts 2 hours; keep it in memory only.

### GET home
```json
{"balances":[{"currency":"IRT","amount":50000}],
 "services":[ServiceShort],
 "orders":[Order],
 "announcement":"","trial":true}
```
`services`: the ones in use, the nearest to its end first (at most 10). `orders`: waiting ones
(`pending` of the last 24 h, and `paid`). `trial`: show the free-trial button.

### GET services → `{"services":[ServiceShort]}`
### GET services/{id}
```json
{"id":12,"title":"…","location":"…","status":"active","used_bytes":0,"total_bytes":0,"percent":null,
 "expires_at":null,"days_left":null,"trial":false,"account":"u_ab12cd",
 "actions":["connect","renew","volume","days","move"],
 "renew":{"amount":150000,"currency":"IRT"},
 "extras":{"currency":"IRT","gb_price":5000,"day_price":3000,"move_fee":10000,
   "volume_options":[5,10,20,50],"day_options":[7,15,30,60]},
 "move_locations":[{"id":2,"label":"فرانسه"}]}
```
Show only the buttons in `actions`. `renew` is `null` when `renew` is not in `actions`.
`move_locations` is `[]` without `move`. Custom amounts of volume/days are allowed besides the options
(1–10000 GB, 1–3650 days).

### GET services/{id}/connect
```json
{"kind":"page","link":"https://x.example/s/…","last_resort":false,
 "configs":[{"name":"DE-1","link":"vless://…"}],
 "apps":[{"id":"v2rayng","name":"v2rayNG","platform":"Android","steps":["…"],"link":"v2rayng://install-sub/?url=…"}]}
```
`kind`: `page` | `subscription` (both: show `link` with copy and QR; `configs` may also be filled) |
`configs` (no `link`; show the configs, QR per config) | `none` (nothing to connect with yet).
`last_resort`: the link is by IP address; say it may not work everywhere. `apps[].link` is `""` when there is no `link`.

### GET catalog
```json
{"currency":"IRT","discounts":true,
 "locations":[{"id":1,"label":"آلمان","custom":true,
   "products":[{"id":3,"title":"یک‌ماهه","volume_gb":30,"days":30,"user_limit":1,"price":150000,"currency":"IRT"}]}],
 "custom":{"gb_min":5,"gb_max":200,"days_min":7,"days_max":90,"gb_price":5000,"day_price":1000,"currency":"IRT"}}
```
`volume_gb: null` = unlimited. `user_limit: 0` = no limit. `custom` is `null` when composed plans are not sold;
a location with `custom:false` cannot make one. Custom price shown = `gb*gb_price + days*day_price`.

### POST orders
`{"key":"<uuid>","kind":…}` with, by kind:
`buy` `location_id, product_id` · `custom` `location_id, gb, days` · `renew` `service_id` ·
`volume` `service_id, gb` · `days` `service_id, days` · `move` `service_id, location_id` (target) ·
`topup` `amount`.
→ `{"order":Order}`. Keep the same `key` while you retry the same attempt; a repeat returns the same order.

### GET orders?before=<id> → `{"orders":[Order],"next_before":0}` (`0` = no more)
### GET orders/{id} → `{"order":Order}`
### POST orders/{id}/code
`{"code":"OFF20"}` → `{"order":Order}`. **The order returned has a new id**: use it from then on.

### POST orders/{id}/pay
`{"method_id":"wallet"}` → `{"type":…,"order":Order, …}`; act on `type`:
- `done`: `result`: `done` | `waiting` (paid, will be made later) | `refunded` | `already`. (wallet)
- `card`: `"card":{"payment_id":7,"code":"K7M2QF","number":"6037…","holder":"","bank":"","amount":150000,"currency":"IRT","deadline":null}`
  — pay exactly `amount` to `number` (`holder`, `bank` may be `""`; `deadline` a time or `null`), then upload the receipt.
- `invoice_url`: `"payment_id":8,"invoice_url":"https://t.me/$…"` → `Telegram.WebApp.openInvoice`, then poll `GET orders/{id}`. (stars)
- `page_url`: `"payment_id":9,"page_url":"https://…"` → open it, then poll. (a payment provider)

An unknown or no longer offered `method_id` → 422 `method_off`.

- `address`: `"address":{"payment_id":10,"code":"K7M2QF","method":"TON","address":"UQ…","amount":2000000000,"currency":"TON"}`
  — send `amount` to `address`, then `POST payments/{id}/hash`.
- `done` may also carry `"result":"held"`: the shop is looking at the payment.

### POST payments/{id}/check
«I have paid» on a provider's page: the provider is asked. Answers `{"order":…}` as it now is; a payment the
provider has not seen leaves the order `pending`.

### POST payments/{id}/hash
`{"hash":"…"}` — the transaction of an `address` payment. Answers `{"order":…}`; the shop decides it.
`422 bad_hash`, `409 hash_used`, `404 not_found`.

### POST payments/{id}/receipt
The **raw picture bytes** as the body (not multipart), one jpeg/png/webp up to 5 MB.
→ `{"order":Order}`. The bot also sends the picture into the user's chat.

### POST orders/{id}/cancel → `{"order":Order}` (empty body)

### GET wallet?before=<ledger id>
```json
{"balances":[{"currency":"IRT","amount":50000}],"currency":"IRT","topup":true,"min_topup":10000,
 "rows":[{"id":9,"delta":-150000,"currency":"IRT","balance_after":50000,"label":"خرید","at":"…"}],
 "next_before":0}
```
`topup:false`: no way to pay a top-up, hide the button.

### POST trial (empty body) → `{"service":ServiceShort}`; the bot also delivers it in the chat.

## Static files
- `/app/` → `index.html`; `/app/open.html`, `/app/open.js`; everything else under `/app/assets/`
  (`[A-Za-z0-9._-]` names; js, css, woff2, woff, ttf, svg, png, jpg, webp, ico, json). vite `base: '/app/'`.
  Nothing else is served (no SPA fallback: route with the URL fragment).
- `index.html` contains exactly `<meta name="bot-username" content="">`; the server fills in the bot's
  @username (without @), for the «open from the bot» screen.
- CSP: no inline scripts, nothing from another origin; inline styles are allowed.
- `assets/` is served `immutable`: names must be content-hashed.
