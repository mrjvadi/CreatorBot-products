# Lane P: payments and subscriptions

Owner decision (D-01 revised, README 1.1): the platform sells only the bot
subscription. The renter sells plans and paid access to THEIR users with THEIR
OWN gateway credentials. The platform wallet and creator are never touched.

## What was built

| Layer | Where |
|---|---|
| Migration | `migrations/0013_payments.sql` (+ `isolation_test.d/0013_payments.sql`) |
| Domain (pure) | `internal/pay` (currencies, prices, state machine, entitlement), `internal/pay/zarinpal`, `internal/pay/zibal` |
| Secrets | `internal/secretbox` (AES-256-GCM), `internal/store/gateway_secrets.go` |
| Store | `internal/store/payments.go`, `gateway_secrets.go` |
| Orchestration | `internal/payment` (Service + public callback handler) |
| Stars plumbing | `internal/stars` |
| Bot | `internal/bot/pay.go`, `user_pay.go`, `cmd_pay.go` |
| API | `internal/web/payments.go` |
| Panel | `web/src/pages/payments/*`, `pages/codes/slots/payments.tsx`, `api/payments.ts`, `i18n/payments.ts` |

### Tables (0013)
`sub_plans`, `payments`, `subscriptions`, `gateway_secrets`, all with the 0002 RLS
pattern and composite FKs. Amounts are integers in the minor unit (IRT toman,
TON nanoton, TRON sun, XTR stars). `payments_ref_once` is a partial unique index
on `(instance_id, method, external_ref)` where `external_ref <> ''` and the
status is not rejected/failed: a replayed reference or a repeated "I paid"
cannot credit twice, and a rejected reference is freed so a typo can be fixed.
`method` also allows `grant` (an admin gave the plan; audit row, never offered).
There is deliberately no CHECK on `codes.entitlement` (SaveCode is Lane 0's and
older data/tests use other strings); the shape (`any`, `plan:<id>`) is enforced
where Lane P writes it, and an unreadable value is never satisfied (fail closed).

### Seam
`codes.entitlement` = `any` | `plan:<id>`. `payEvidence` (an `EvidenceProvider`)
sets `gate.Evidence.Entitled` from unexpired subscriptions, or from the free
quota (`pay.free_quota` deliveries). A code with no entitlement never touches
the database. `gate.Decide` is unchanged. When the gate says
`entitlement_required`, `bot.go` calls `b.paywall` (one edit, see below) which
offers the plans that unlock the code; with nothing for sale it falls back to
the old plain message.

### The money flows
* **Zarinpal / Zibal**: `Begin` opens a pending payment at the plan's price,
  requests the gateway with the renter's key (toman sent as RIAL, no currency
  parameter, so toman/rial can't be confused), stores the authority (also as
  `external_ref`), gives the user a pay link and an "I paid" button. `Verify`
  uses ONLY the stored authority and stored amount and asks the gateway; the
  client's query string is never read. Zarinpal code 101 (verified before) is a
  success, never a second credit. An amount mismatch (Zibal reports the amount;
  Zarinpal answers -50) marks the payment `failed`.
* **Card / TON / TRON** (manual): the user gets the card/address and amount, sends
  a reference/tx hash (format-checked; a reference already used is refused). The
  owner and every admin with `manage_users` get Confirm/Reject buttons; the panel
  queue does the same. Nothing is verified on-chain.
* **Stars**: `sendInvoice` currency XTR, empty provider_token, payload `pay:<id>`;
  `pre_checkout_query` is answered only if payment, user, currency and amount all
  match; `successful_payment` confirms with the charge id as `external_ref`; a
  receipt that matches nothing is refunded at once and admins are told;
  `/refund` and the panel refund call `refundStarPayment` and take the days back.
* **Confirm is the one place access is granted** (`Store.ConfirmPayment`): it
  locks the row; already-confirmed returns `changed=false` and grants nothing, so
  two admins, a double click and a repeated callback credit exactly once.
  Buying again while active extends from the old expiry.

### Gateway callback: the choice
`PRODUCT_PUBLIC_ADDR` / `PRODUCT_PUBLIC_URL` exist in `platform-contracts`
`product/v1` (`Instance.PublicAddr/PublicURL`). When set, `cmd/uploaderd` serves
`GET /pay/cb/{id}` on the public listener and uses `PUBLIC_URL/pay/cb/<id>` as
the gateway callback. The handler ignores the query string, verifies server to
server and is throttled per payment. When not set, the callback is the bot's
t.me link and the user presses "I paid" (`pay:v:<id>`), which verifies the same
way. Zarinpal may refuse a callback domain that does not match the renter's
registered terminal (error -14): that is the renter's gateway setup.

### Secrets
Merchant keys: AES-256-GCM, key from the host env `UPLOADER_ENCRYPTION_KEY`
(64 hex chars). Ciphertext is bound to `instance|method` as AAD. No key: the
write is refused (`store.ErrNoKey`; bot says so; API 503), nothing is stored,
the rest of the product still works. Write-only: the API returns only
`secrets: {zarinpal: true|false}`. In the bot the key is typed in a follow-up
message that is deleted immediately and never echoed. Errors and logs never carry
the value (tests assert it). Card number and wallet addresses are plain settings.

## Bot commands
`/plans` (anyone): what is for sale and what you hold, buy buttons.
Admin: `/plan ls|add|on|off|title|price|days|rm` (manage_settings),
`/payset` (status), `/payset on|off <method>`, `card`, `ton`, `tron`, `quota`,
`sandbox`, `key <zarinpal|zibal> [clear]` (manage_settings),
`/paywall <code|all> <plan_id|any|off>` (manage_codes),
`/grant <user> <plan>`, `/revoke <user> <plan>`, `/payments [status]`,
`/refund <payment>` (manage_users). Callbacks: `pay:` (buy flow), `pa:c|r:<id>`
(admin Confirm/Reject, manage_users). Non-admins get "unknown command".

## API routes
`GET|POST /api/plans`, `PUT|DELETE /api/plans/{id}`; `GET /api/payments?status=&method=&before=`;
`POST /api/payments/{id}/confirm|reject|refund`; `GET|POST /api/subscribers`,
`DELETE /api/subscribers/{user}/{plan}`; `GET|PUT /api/settings/payments`;
`PUT /api/codes/{slug}/paywall`; `PUT /api/paywall` (all codes).
Public listener: `GET /pay/cb/{id}`.

## Panel pages and states
`/payments` (nav "Payments"), tabs by permission:
* Payments queue: filters status/method; states loading, error + retry, empty
  ("nothing is waiting" / "no payments here"), rows with status pill, reference,
  "waiting for the user's reference", Confirm / Reject (confirm dialog) / Refund
  stars (confirm dialog); waiting-count badge on the tab.
* Plans: list, empty state, New/Edit dialog, switch on/off, Delete (confirm).
* Subscribers: active-only switch, empty state, Give a plan dialog, End subscription (confirm).
* Settings: methods with on/off + ready state, a warning when the host has no
  encryption key (key fields disabled), payee details (card, holder, TON, TRON,
  free quota), gateway keys with "Key is set / not set", password field, Save/Remove, Zarinpal test mode.
* Code editor: a "Paid access" card (`pages/codes/slots/payments.tsx`): Free /
  any active subscription / one plan; warning when nothing is on sale.

## Tests
* `internal/pay`, `pay/zarinpal`, `pay/zibal`, `secretbox`, `stars`: unit tests with fake HTTP servers.
* `internal/store/payments_test.go` (real Postgres, app role): concurrent confirm
  once, duplicate reference, state machine and refund, expiry and extension,
  plan-in-use guard, secrets encrypted / refused without key / AAD / unreadable
  across instances, cross-instance isolation.
* `internal/payment/service_test.go`: gateway verify (forged callback grants
  nothing, repeats credit once, amount mismatch fails), no-key fail-closed with
  no secret in logs, manual flow with concurrent admins, Stars flow incl.
  unmatched receipt refund.
* `internal/bot/pay_test.go`: end to end paywall with card to card, expiry gates
  again, free code never paywalled, no plans falls back, free quota, strangers
  see "unknown command", merchant key message deleted and never echoed, refused
  without a host key, grant/revoke.
* `internal/web/payments_test.go`: permission matrix, secrets write-only and
  503 without key, idempotent decisions, paywall validation.

## Gateway documentation (sources)
* Zarinpal v4: https://docs.zarinpal.com/paymentGateway/connectToGateway.html
  (request/verify, StartPay, codes 100/101), `/sandBox.html` (sandbox host, "S"
  authorities), `/errorList.html` (-50, -51, -54...), `/moreFeatures/currency.html`
  (currency IRR/IRT; we always send rial and no currency). Read 2026-11-02.
* Zibal: official SDK https://github.com/zibalco/gateway-nodejs (`src/index.js`,
  Readme.md: `/v1/request`, `/v1/verify`, `start/<trackId>`, result codes) and a
  live probe of `https://gateway.zibal.ir/v1/request` + `/v1/verify` with the
  public test merchant `zibal` (request `result:100,trackId`, unpaid verify
  `result:202`). help.zibal.ir is JS-rendered and its API pages could not be read
  as text, so the Zibal client rests on the SDK and the probe, not the doc site.
  Zibal `refNumber` / `amount` fields on a PAID verify were not observed live
  (test merchant never pays): that branch is verified against fakes only.
  Zarinpal live behaviour was not exercised (needs a real merchant id); its
  client follows the docs and is tested against fakes: UNVERIFIED against the live service.

## Known limits
* **SDK gap (move to platform-sdk-go):** `tg.Update` has no `PreCheckoutQuery`,
  `tg.Message` no `SuccessfulPayment`, and there is no `SendInvoice`,
  `AnswerPreCheckoutQuery`, `RefundStarPayment`. `internal/stars` fills in: an
  `http.RoundTripper` sniffer on `getUpdates` (synchronous, so the offset is not
  acknowledged before the payment is recorded) plus a small API client; `main.go`
  wraps the tg client (`stars.Telegram`). When the SDK has these, delete `internal/stars`.
* Manual payments are not verified on-chain; admins decide.
* Plans have one currency, so selling the same thing by card and by Stars needs two plans.
* "All codes" paywall is a bulk apply; codes created later are not auto-gated.
* P-116 (custom paywall text) not built; the text is fixed.
* A Stars `successful_payment` seen by the sniffer is processed synchronously in
  the poll; if the process dies between recording and acknowledging, Telegram
  redelivers and the idempotent confirm makes it a no-op.
* Gateway payments left pending are not auto-expired.
