# Moving the VPN bot onto kit/payments — plan (steps 1–3 built)

Read from the tree on 2026-12-28 while another change to this product was in
progress: check line numbers and the next free migration again before coding.

## Scope

vpn keeps its orders, its `payments` table and its wallet. The engine takes over
methods, cards, checkout, proofs, gateways, webhooks, bank SMS and the payment
pages. Nothing old is dropped or rewritten.

## Old → engine

| Today | After |
|---|---|
| `settings.card_number`, `card_holder` | `Adopt` → method `card` + one `pay_cards` row; on when a number was set |
| `settings.stars_rate` | method `stars`, field rate; on when > 0 |
| wallet | `KindWallet`; `store.PayOrderWithWallet` → `Engine.PayFromWallet` |
| `store.OpenPayment` | engine checkout; `Orders.Record` inserts the row |
| `SubmitReceipt`, `DeclineProof`, `AskProofAgain` | engine proof calls; `Record` copies receipt and reference |
| `ApprovePayment` / `RejectPayment` | `Engine.Approve` / `Reject` |
| Stars pre-checkout and paid (`sales.go`) | `Engine.PreCheckout` / `StarsPaid` |
| `RefundOrder` (to the wallet) | stays; in the same tx `Engine.MarkRefunded` for the paid row |
| payment list and receipt view (`web/api_money.go`) | `payhttp` + webkit pages; the receipt stream stays |
| `payment_messages` (kit/paymsg) | unchanged, driven from `Events` |
| existing payments rows | `Import` at every start (pending, approved, rejected, refunded) |

`orders` side:

| Call | vpn does |
|---|---|
| `Payable` | lock the order; `pending` only, else `ErrClosed`; amount after discount; `Topup` for top-ups |
| `Record` | insert, or move `where id = $1 and status = <was>`; zero rows → `ErrDecided` |
| `Settle` | today's `settleOrder`: pending → `paid`, top-up → credit; closed order → credit, `late = true` |
| `Paid` | hand to delivery (below) |

State mapping for `payments.status`:

| Engine | Row |
|---|---|
| open, review, held | `pending` |
| paid | `approved` (referrals and reports keep working) |
| rejected | `rejected`, order cancelled as today |
| failed | `rejected`, order **not** cancelled (`pay_details.state` tells them apart) |
| refunded | `refunded` |

New gateway kinds are stored as `method = 'gateway'` (the check already allows
it) with a new column `gateway_kind`.

## Migration (next free number, 0018 when read)

1. `kit/payments/schema.sql` with the instance function and app role; prove it
   with `AssertSchema`.
2. `payments.gateway_kind text not null default ''`.
3. Recreate `payments_reference_once` to include `gateway_kind`, so two
   gateways may return the same reference (no `on conflict` in `payments*.go`
   depends on it).
4. A deferred constraint trigger: a `gateway` payment may become `approved`
   only when its `pay_details.state` is `paid` at commit. See rollback.

## Delivery: slow panel, edge down

Facts that decide the design:

- `Paid` returns nothing and the engine then sets `done_at`. It calls `Paid`
  again only if the process died first. **The retry owner stays
  `sales.Recover`** (orders still `paid`, every minute, older than 2 minutes).
- `Paid` runs inline in `Approve`, webhooks, Stars and `Tick`. A panel call
  there (15 s timeout, several candidate panels) would stall all of them.
- `Settle` runs inside the payment's transaction: **no panel or network call**.

Design:

- `Paid`: for a top-up, send the message. Otherwise put the order id on a
  bounded queue served by a few workers that call `Sales.Complete`. A full queue
  drops the id; `Recover` finds it.
- Wallet purchases in the bot and mini app keep calling `Complete` themselves,
  because they show the result. `Paid` does nothing for `KindWallet`.
- **One lock per order inside `Complete`, then re-read the status.** Today only
  renew/extra hold a lock (per service). Buy and move have none, and with
  workers + `Recover` + a button two runs can overlap: while the first is
  making the account (the order is still `paid`), the second may fail, refund
  it first and discard the account; the first then reports success for a
  refunded order. A delivered order cannot be refunded (`RefundOrder` takes a
  `paid` order only), and `Recover` starts only after 2 untouched minutes.
  Fixed in step 1 (`sales/complete_lock_test.go` reproduces it).
- The lock is in process. One container per bot makes that enough, except for
  the overlap of a rollout; renew's `ResetUsage` is not safe to run twice.

Outcomes stay as they are today:

| Case | Order | Money |
|---|---|---|
| edge/exit down (`panel.ErrOutgoing`) | stays `paid`, told once, retried by `Recover` | held |
| panel down, slow or refusing | `refunded` | to the wallet |
| our database fails | stays `paid`, retried | held |
| crash after `Settle` | `Paid` again by `Tick`, or `Recover` | held |
| account made but the answer timed out | existing discard, then refund | to the wallet |

One existing weakness to fix with it: `Recover` takes the 50 oldest paid orders
by id, so 50 orders waiting on one dead edge starve newer ones. Order by
`updated_at` and touch it on every attempt.

Question for you: should a merely slow panel wait and retry, like a dead edge,
instead of refunding at once? The plan keeps the refund.

## Expiry and late money

`ExpireDiscountOrders` and `ExpireHeldOrders` may cancel an order while its
payer is on a gateway page. Money arriving later goes to the wallet (`late`), so
nothing is lost, but they should skip orders with a live page (`ask_until` in
the future).

## Rollback to the previous version

Old code ignores the `pay_*` tables. Paid orders are ordinary `paid` orders, so
the old `Recover` delivers them. Lessons from the uploader rollback test:

| Risk | Plan |
|---|---|
| a method switched off in the panel comes back on | mirror it: blank `card_number`, set `stars_rate` 0; the values stay in the engine |
| old bot shows a card the owner disabled | mirror the first enabled card's number and holder on every card change |
| a switch or card changed in the old version is ignored after upgrading again | keep what was last mirrored; at start, a differing setting is applied to the engine |
| old admin approves a pending `gateway` row by hand (no receipt needed there) | the trigger in step 4 refuses it |
| gateway return and webhook addresses answer 404 | accepted; the new version asks again when started (`Import` + `Tick`) |

Until step 5 the settings stay authoritative for card and Stars (the engine
follows them at start and before a payment opens); the two-way mirroring above
is built with the panel pages.

Proof before release, as done for uploader: build the released version from its
snapshot, run its tests on the migrated database, then old → new → old → new
with a pending card, a receipt in review, an open gateway page, a paid and
undelivered order, and a refund.

## Switches, language, outgoing

Every new capability goes through `Config.Switch` to a vpn feature switch, off
by default. All texts come from language files. Gateway requests keep the
engine's default HTTP client (the outgoing exit). Panel changes reach the audit
log through `payhttp.Admin.Changed`, as in uploader.

`PublicURL`: the bot uses the platform's public address only when it is an
https domain (the rule of the web app). Without one the engine gets "" and hides
every gateway that needs a return address. The `/pay/` routes are step 4.

## Order of work and size (estimates, lines)

| Step | Production | Tests |
|---|---|---|
| 1. per-order lock, `Recover` order | 80 | 150 |
| 2. migration, `Orders`, `Adopt`, `Import` | 450 | 500 |
| 3. replace card, Stars, wallet paths in `sales` and `store` | +350 / −450 | 500 |
| 4. bot screens and mini app (method list, gateway page, proofs) | 500 | 300 |
| 5. admin pages (webkit), audit, mirroring | 300 / −250 | 250 |
| 6. delivery workers, expiry, `Tick` | 150 | 250 |
| 7. rollback proof, screenshots, docs | — | — |

Files touched most: `sales/sales.go` (613 lines; its payment half moves to new
files under 300), `store/payments.go` (364, same), `web/api_money.go` (489),
`bot/buy.go`, `webapp/pay.go`, `webapp/receipt.go`.

## Not covered

No auto-renew, no several-cards rules beyond the engine's own, no change to
prices, referrals or the wallet ledger.
