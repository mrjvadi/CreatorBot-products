# W3 — sales settings (details of SPEC-WEB-V2.md §W3)

Owner 2026-12-22: «W3 هم شروع کن». Two steps, one after the other:
**W3a** = data, rules, API and bot. **W3b** = web pages and broadcast. Release needs the owner's OK.
Already there, do not rebuild: categories, products, orders and payments pages, users page,
card-to-card details (settings `card_number`, `card_holder`), wallet, receipts.

## Common rules
- Migration `0005_sales.sql`, expand-only, RLS forced on every new table, each listed in `tenantTables`.
- Money is integer minor units of the bot's currency; percent results round down. No floats.
- The price is worked out by one pure function (`internal/pricing`): input = base price, discount;
  output = amount to pay + discount given. Bot, API and order creation all use it.
- An order keeps what it was sold for (base amount, discount, code). Later edits never change it.
- `$n = 0 or` filters are cast: `$n::bigint = 0 or`. Every list filter has a test with an id > 2^31.
- Every change by an admin leaves one audit line. Lists are never null.

## W3a
**S1 Plan templates.** A fixed list in code (1, 2, 5, 10, 20, 30, 50, 100, 200 GB × 30 days), no prices.
The admin picks rows, category, locations and gives price per GB; the API creates ordinary products
in one transaction. Importing the same list twice skips products with the same title and says so.

**S2 Custom plan.** Settings: on/off, price per GB, price per day, min/max GB, min/max days. The user
picks location, GB and days. The server computes the price from settings at order creation and never
trusts a price or limit from the callback. Off unless both prices > 0.

**S3 Discount codes.** `code` (case-insensitive, unique per instance), percent (1–100) or amount,
max uses (0 = no limit), uses per person (default 1), smallest order, expiry, enabled.
- For buy, renew and custom plans. Never for wallet top-up.
- A use is reserved in the same transaction that creates the order, under a row lock, so max uses and
  per-person limits hold under concurrent buyers. A cancelled, rejected or expired order gives it back
  once. Fulfilment keeps it.
- The amount never goes below 0. An order of amount 0 is fulfilled without a payment method.
- A used code can be disabled, not deleted.

**S4 Free trial.** Settings: on/off, GB (or MB), hours, tests per person (default 1), location.
- The claim is atomic: concurrent taps give at most the allowed number. If the panel fails, the claim
  is given back.
- Trial services are marked, cannot be renewed or extended, are left out of revenue, and are removed
  from the panel and the bot one day after they end, by the existing jobs.

**S5 Referral.** Settings: on/off, percent (0–50). Link `t.me/<bot>?start=ref_<id>`.
- The inviter is stored only when the user row is first created; never changed, never oneself.
- Reward = percent of what the invitee really paid for a buy/renew/custom order (after discount),
  credited to the inviter's wallet once per order (unique key on the order). Top-ups, trials, admin
  grants and orders of amount 0 give nothing.
- If the order is refunded, the reward is taken back once, down to a balance of 0 at the lowest.
- Bot: the user sees their link, number invited and total earned. API: totals and list per inviter.

**API** (permission-gated like its neighbours): discounts CRUD, templates list/import, trial, custom
plan and referral settings, referral totals. Own files `internal/web/api_sales_*.go`.

**Tests required:** pricing table test; 50 concurrent orders on a code with 10 uses → exactly 10;
per-person limit; release happens once; amount-0 order; concurrent trial claims; trial given back
when the panel fails; trial removal a day after; referral once per order even if fulfilment is
replayed; no self-referral; an existing user cannot get an inviter; refund reversal once; tampered
callback data cannot change a price; isolation between instances; non-admin and read-only are refused.

## W3b
- One «فروش» area: plans + templates, custom plan, discount codes, free trial, referral, payment
  methods (card, Stars). Settings that live there leave the general settings page.
- Bot members list (joined, last seen, services, invited by) and the orders queue: waiting first.
- Broadcast: audience (all, active service, expired, never bought), text + optional button, preview to
  the admin, exact count before sending, pause/cancel, progress. Stored queue that resumes after a
  restart without sending twice, at most 20 messages a second, honours Telegram `retry_after`, marks
  who blocked the bot. Check the uploader's broadcast first; share through products/kit, do not copy.
