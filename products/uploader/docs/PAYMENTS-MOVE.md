# Uploader on the shared payment engine (kit/payments)

Spec: `products/kit/SPEC-PAYMENTS.md`. Migration: `migrations/0031_payment_engine.sql` (expand only).

## Old thing → engine thing

| Old | Now |
|---|---|
| `settings` rows `pay.*` (on per method, card, holder, TON/TRON address, Zarinpal sandbox) | `pay_methods`, `pay_cards`; the old rows are still read once and still written by the bot's own settings screens |
| `gateway_secrets` (Zarinpal, Zibal keys) | sealed in `pay_methods.secret`; the old rows are kept and written by `/payset` |
| `internal/pay/zarinpal`, `zibal`, `pay.Gateway` | `kit/payments/drivers` |
| `internal/payment` begin / verify / confirm / reject / receipt | `payments.Engine` (`Open`, `Check`, `Approve`, `Reject`, `SubmitReceipt`, `Submit`); `payment.Service` is a thin front on it |
| `payments` table | stays the order record (`Orders.Record`); engine facts sit beside it in `pay_details` |
| access grant inside `ConfirmPayment` | `Orders.Settle` (same transaction as the state change) |
| "payer told" | `payments.notified_at`, claimed once in `Paid` |
| `/pay/cb/{id}` callback | `payhttp.Public`; old callback addresses are still served |
| `GET /api/payments`, `confirm`, `reject`, `GET/PUT /api/settings/payments` | `payhttp.Admin` under `/api/pay`; `GET/PUT /api/settings/free-quota` |
| Panel queue and method settings | `@kit/payments` pages: `/payments` (first tab), `/payment-methods`, `/payment-deposits` |
| Paying from the balance (no method of its own) | still uploader's own path, gated by the engine's `wallet` method (adopted as on) |

Orders sold: plan, series, one episode, top-up (`internal/pay/order.go`).

## Existing data

At every start `payment.Service.TakeOver` (idempotent, changes and removes nothing old):

1. Adopts each method that was ever set, on or off exactly as it was. A method that exists is left alone.
2. A card number of 12 to 30 digits that the bot already took is kept, even if it is not a 16 digit card. A new number entered now must be a valid 16 digit card (checksum included).
3. If Zarinpal or Zibal was on, the `pay_online` switch is set on (only if the owner never touched it). `pay_sms` and `pay_auto_approve` start off; so do all new methods.
4. A merchant key is taken over only when the host has its encryption key; otherwise at a later start.
5. Gives every payment except hand grants a `pay_details` row. Pending card/TON/TRON payments with proof wait for review; those without stay open. Pending gateway payments are asked about by themselves for 24 hours after they were made, later only when the payer or a return asks.

## Rollback to the previous version

Nothing old is dropped or rewritten, so the previous version runs on the same database. Tried against the released 0.4.0 (its own store and payment tests pass on a database at 0031; then: new version writes, 0.4.0 acts, new version starts again).

What works in 0.4.0:

- Pending card, TON, TRON and Stars payments are ordinary `payments` rows: it takes receipts for them and confirms or rejects them. Engine states `open`, `review` and `held` all read as `pending`.
- A pending Zarinpal payment opened by the new version: the reference is copied into `payments` by a trigger, so «I paid» verifies and grants it.
- A refund made on either side stays done; nothing is refunded or granted twice.
- A method switched on or off on the panel is mirrored to `pay.on.<method>` (card counts as on only while a card is on), so 0.4.0 does not switch it on again.

What does not:

- `/pay/r/…`, `/pay/h/…` and `/pay/deposit/…` answer 404: a payer returning from a page the new version opened, a gateway webhook and a bank SMS are not received. The payer has to press «I paid».
- A payment at a new gateway shows as `zibal` in the admin list; «I paid» says it has not reached the gateway and it cannot be confirmed by hand. It waits for the upgrade to return.
- The card number is **not** mirrored: 0.4.0 shows the card saved in the bot before the upgrade, even if the panel has since switched it off or replaced it. Check the card in the bot after a rollback.
- The `pay_online` feature switch is unknown to 0.4.0: gateways switched off by it, and not by their own switch, are offered again.
- New methods and new panel settings are not visible.

Upgrading again: `TakeOver` picks up what 0.4.0 decided, received or opened; it never moves a decided payment back. It does **not** read switches again: a method switched off in 0.4.0 is on again after the upgrade.

## Behaviour that differs from before

- A gateway reporting a different amount now holds the payment for a person; before it was marked failed.
- Pressing «pay» again shows the payment already open.
- A second Stars charge for a paid payment is returned.
- A card number is stored and shown as digits only (spaces typed by the owner are not kept).
- The Telegram notice to admins about an expired discount code takes its wording from the locale file.
- People and admins see the tracking code, never the row number; `/refund` takes the code.
- The panel's payment list shows no hand grants (they are on Subscribers).
- Method, card and allow-list changes made on the panel are in the audit log (`pay.*`), with the names of the changed fields only.
- The bank SMS page is in the menu only while `pay_sms` is on, or while a deposit still waits for somebody. The panel reads this when it loads.
