# Uploader: wallet, series, link items (owner request 2026-12-19)

RULE ZERO for every agent: query the graph first
(`cd ../rewrite-graph && export PATH=$HOME/.local/bin:$PATH && graphify query|explain`), refresh it
after changes. Standard `rules/25-code-quality.md`; shared Go in `products/kit`, shared web in
`products/webkit`; migrations expand-only; gate `./devstack/check.sh products/uploader products/webkit`.
Persian UI, compact; invoke `ui-ux-pro-max` before UI work; screenshots with the existing harness.
Builds on the 2026-12-19 payment fixes (receipt photo, message edits on approve/reject, lifetime plans).

## A. Wallet (موجودی حساب) — per bot, per user
- Balance per (user, currency) using the bot's existing `pay.Currency` values; amounts in minor units;
  never negative (DB check + conditional update, like the old vpn-bot `DeductBalanceIfEnough` lesson).
- Ledger table (append-only): user, currency, delta, reason (topup | purchase | refund | admin_adjust |
  reversal), payment id / code / series ref, actor, note, created_at. Balance = cached sum, updated in
  the same transaction as the ledger row.
- Top-up: bot menu «شارژ حساب» → amount (presets + custom, min/max from settings) → the same payment
  methods as plans (card-to-card with receipt photo, gateways, Stars, crypto as configured). A payment
  of kind `topup` credits the wallet when confirmed (panel/bot approve, gateway verify), once
  (idempotent on payment id).
- Paying: every purchase (plan, paid code, series, single episode) offers «پرداخت از موجودی» first when
  the balance covers it; deduct atomically, record ledger + a payment row with method `wallet`. If the
  balance is short, show the shortfall and offer the other methods for the full price (no split payments
  in v1).
- Refund of any paid payment can go back to the wallet (panel option), with a ledger row.
- Panel: user detail shows balance + ledger (paged); admin manual increase/decrease with required note
  (audited); settings: top-up on/off, min/max, presets. Bot: «حساب من» shows balance and last 10 rows.

## B. Series (مجموعهٔ چندقسمتی)
- A series = a folder marked as series (reuse the archive layout `سریال‌ها/<title>/فصل N`, episodes are
  codes). Fields: title, cover photo, description, price for the whole series (optional),
  price per episode (optional), currency, sort, visible. At least one price or free.
- Buying the whole series grants all current AND future episodes. Buying one episode grants that
  episode. Purchases are stored as entitlements (user, series or code, payment id, at); delivery checks
  them (extend the gate — Entitlement / a new series check — without breaking existing gates).
- Bot: «مجموعه‌ها» list → series page with cover, description, price buttons, and two sections:
  «خریداری‌شده» (episodes the user owns) and «جدید» (episodes added since the user last opened the
  series, or not owned yet). Episode buttons deliver (owned) or offer purchase (not owned).
- New episode added → every whole-series buyer gets one short notice (batched, rate-limited, respects
  blocked users) with a button to the episode.
- Panel: series list/editor (cover upload, prices, episode order, add episode = existing code create
  flow inside the season folder), buyers count, revenue.

## C. Link items (لینک خصوصی یوتیوب و …)
- New item kind `link`: an https URL (YouTube or any https; validate scheme/host, max length) + button
  text (default «تماشا در یوتیوب» for youtube.com/youtu.be, else «باز کردن لینک») + optional caption.
- Delivered as a message with an inline URL button; respects protect_content and auto-delete like files.
- Panel code editor: «افزودن لینک» next to file upload. Bot admin can add a link item by sending a URL
  while adding items.
- Note shown to the admin once: an unlisted YouTube link can be forwarded by a buyer; a real "private"
  video only opens for Google accounts invited in YouTube.

## Tests
Wallet: top-up confirm credits once; concurrent purchases cannot overdraw; refund to wallet; admin
adjust audited; ledger sums equal balance. Series: whole purchase grants future episodes; single
episode only that one; «جدید» logic; notice to buyers once per episode. Link: validation, delivery with
button, protect/auto-delete apply. Existing tests stay green.

## Built (2026-12-19)
Migrations 0021 link items, 0022 wallet (balances, append-only ledger, `kind`/`code_id` on payments, hidden system plan),
0023 series (series, entitlements, seen, notices, episodes). Decisions: a purchase paid from the balance has no
`payments` row (the method CHECK cannot be widened without a contract file), its ledger row is the record;
top-up, series and episode payments reuse `payments` and point at the hidden system plan (`sub_plans.system`).
Code: store/wallet.go, store/series.go, payment/wallet.go, bot/user_buy.go, user_wallet.go, user_series.go,
web/wallet.go, web/series.go, code/link.go. Not done: series in backup/restore; refund of a wallet-paid purchase.
