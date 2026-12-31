# «ساب‌ها» (sub groups)

A sub is an ordered list of lines (hosts or plain inbounds) taken from the
configs of **any number of panels**. A product may have one sub; one service
may override it. The customer's link and token never change: the next refresh
shows the new list, in the sub's order.

## Words
- **item**: one (config, inbound) plus an optional host of ours (no host = the
  panel's own line of that inbound, as it is), **or** a display line (no config behind it).
- **effective sub**: the service's own sub if it is on, else its product's sub
  if it is on, else none (for the switch, see «Switched off»). A service on
  a manual panel, and an `on_hold` service (not started yet), has none.
- **account** (`service_accounts`): the service's account on one panel.

A service with no sub and no account rows behaves exactly as before and makes
no extra panel call.

## Rules of a sub
- Name, on/off, up to 50 items. A host may be in several subs.
- Manual (stock) panels are refused: they enforce neither volume nor expiry.
- A 3x-ui that keeps a client in one inbound can give at most one config.
- A sub that is in use (a product, or a live service) cannot be deleted.
- Off, or with no usable item (all hosts off or deleted, configs vanished):
  treated as not set, so the customer is never given an empty list. What the
  customer gets is still built by us, never the panel's own link or body
  (LAW-BOT-VPN-10). A config gone from its panel is quarantined at the first
  complete sync that misses it and deleted at the second consecutive one; an
  empty or incomplete inventory marks and deletes nothing.
- A deleted host or config leaves the sub by itself. A host switched off is
  skipped. A config switched off *for sale* still serves in a sub.

## Display lines
Lines that only **show text** in the app's list: the customer's name, expiry,
usage, a notice. They connect to nothing.

- A line is a text (1 to 128 characters, no control characters), an on/off and
  a place in the sub's order among the panel lines; a new one goes to the top.
  At most 10 per sub, not counted in the 50.
- Variables are those of host remarks that speak about the account:
  `{USERNAME} {DATA_USAGE} {DATA_LIMIT} {DATA_LEFT} {USAGE_PERCENTAGE}
  {DAYS_LEFT} {TIME_LEFT} {EXPIRE_DATE} {JALALI_EXPIRE_DATE} {STATUS_EMOJI}`,
  expanded by the same code at every fetch. `{SERVER_IP} {SERVER_IPV6}
  {PROTOCOL} {TRANSPORT}` are refused: there is no server. Unlimited volume or
  time reads «∞»; digits are Latin. Another `{WORD}` stays as written.
- In a right-to-left text a value that starts with a digit gets an invisible
  left-to-right mark (U+200E), so an app shows «3.2 GB» and a date in order.
- In the panel, ready texts and rows show what a sample customer's app lists;
  codes appear only in the text field. One tap on a ready text adds the row,
  «افزودن هر چهار ردیف» adds them all; five values are offered first, the rest
  under «بیشتر».
- The link: `vless://00000000-0000-4000-8000-0000000000NN@127.0.0.1:1`,
  `type=tcp`, no TLS, the text as its name. VLESS with a well-formed id is what
  the common apps import; loopback port 1 is the customer's own machine, where
  nothing listens, so it can reach nobody and resolves no name. NN differs per
  line so that apps do not merge them.
- **Only in the body an app fetches** (feed, base64, Clash). The page's list
  and copy-all, the Mini App and the bot's messages leave them out: they show
  usage and expiry already, and nothing counts them as configs.
- **Clash:** they are only in the manual select group, after the real proxies;
  never in the automatic (url-test) group.
- They only accompany real lines. A sub with none is empty and treated as not
  set; the fallback that keeps a customer connected is our built list and
  carries them beside its real lines.
- **Expired, used-up and switched-off services** are still served the sub's
  stored lines, as before; the display lines are served with them and show that
  state (`{STATUS_EMOJI}` follows the date and volume even before the job has
  marked the service). A removed or on-hold service gets none.
- Switch `subs_info` (on): off, they are left out; nothing is deleted.
- Stored in `sub_info_lines`, not in `sub_items`: older bots read
  `sub_items.config_id` as a number and would fail on an empty one; they never
  read this table. A sub saved by one keeps the rows (their places may shift).

## Accounts
The first panel a sale reaches is the service's own panel (`services.panel_id`);
the others are rows of `service_accounts` (the own panel has a row too). Sales
try only healthy, enabled panels of the sub, in the sub's order.

- Account names: the service's name when we generated it for an order, else a
  name derived from instance, service and panel. A retry therefore finds the
  account it made and never makes a second one.
- An account holds exactly the configs its sub needs (`SetInbounds`; on 3x-ui
  only adding, never detaching). A sub change adds accounts, and switches off
  (not deletes) the ones no longer needed.
- **Nobody is cut off by a change.** While not one account the sub asks for has
  been made and switched on (new panel down, disabled, or refusing to create),
  every account that already works stays on, its lines keep being delivered
  and its usage keeps counting. A later pass switches it off.
- Every change (buy, renew, volume, days, reset, on/off, revoke, device limit,
  delete) is written to our record first; the accounts are then brought to it
  by one idempotent reconciliation, run at once and again by the job until it
  succeeds (per-account backoff, last error kept and shown to the admin).
- Removing a service deletes all its accounts; the rows stay until each panel
  confirmed it.

## One volume, one expiry
- Each account keeps `counted` (bytes of this period) and `last_remote` (the
  panel's counter when last read). New bytes = `remote - last_remote`, or
  `remote` when the counter went down (the panel reset it). The service's used
  volume is the sum of `counted`.
- A panel that does not answer changes nothing: its last known figure stays.
- A reading that started before the one already stored is ignored, and a
  listing taken before our last write to an account (`written_at`) never
  triggers a repair of it.
- Renewal and reset zero `counted` in the same transaction as the money, and
  mark every account to have its panel counter reset.
- Each panel gets the limit `its own counter + what is left of the total`, the
  same expiry, and is switched off when the total is reached or the time ends.

**Overshoot.** Panels cannot share a total. Between two syncs (5 minutes) each
of N panels may let through what was left at the last sync, so the worst case
is `volume + (N-1) x remaining_at_last_sync` (plus the 10 %/64 MiB step below
which a limit is not rewritten). In practice it is bounded by line speed x 5
minutes per panel, and shrinks as the volume runs out. We accept this rather
than split the volume between panels, which would cut off a customer who uses
only one of them.

## Purchase with a failing panel
Delivered as soon as one panel works; the others are retried by the job and the
admins are told which is pending. None works: the old refund path. Renewal and
volume/day purchases: at least one account must answer before the money is
applied, else refund. Money is applied in the one existing transaction.

## Delivery
The page, the feed, the bot's message without a domain and the admin's card
all use the same composed list. The panel's own subscription link is internal
only and is never given to a customer, and its body or ready Clash profile is
never passed through: every output is built by us (LAW-BOT-VPN-10). The feed
reads the lines stored by the job (no panel call per open); only an account
with no stored lines is asked, in parallel, with a 3 s limit. A panel that is
down keeps serving its last lines. A new or changed account appears after the
job (at most 5 minutes) or at once after an action on that service.

## Switched off (`feature.subs`)
- A new sale, and a service that has only its own account, behave exactly as
  without subs: no account rows, no extra panel call. Choosing a sub for such a
  service has no effect until the switch is on again.
- A service that already has several accounts keeps them: they stay on, usage
  stays the sum, renewal and extra volume reach every panel, and the page and
  feed still show the composed list. Nobody is cut off and no usage is lost.

## Not covered
Moving a sub service to another location is refused (its panels come from the
sub). The sharing check and the live online view look at the own panel only.
