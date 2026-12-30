# promo — ربات تبلیغات

The customer's own ad manager. Their other bots (uploader, guardian) pair with it
and pull the join buttons they should show; their ممبر pairs with it so every
button can carry its own invite link and joins can be counted per ad and bot.
Spec: `SPEC.md` (P1 built here; P2 banners is a later phase); code rules:
`rules/25-code-quality.md`.

## Layout

```
cmd/promod/            main (kit/run), serve.go (wiring)
migrations/            0001_promo.sql (RLS forced, role promo_app, bot_links from kit/link)
internal/admin/        permissions (ads, bots, stats, admins, settings) and the admin-changes-admin rule (pure)
internal/ads/          the domain: validation, targets, plan + rev, states, timeline (pure)
internal/settings/     whitelist of owner settings (pure)
internal/texts/        every sentence and button label, Persian (pure)
internal/store/        pgx on kit/pgstore; tenant isolation by RLS
internal/fleet/        connected bots = pairings made as provider + their tags
internal/members/      the paired ممبر: channels, member.invite, member.stats
internal/attribution/  invite links per (ad, bot), join counting, join cap, end by date
internal/linkapi/      promo.plan for kit/link's Server
internal/helper/       posting through the platform's helper bots (helpertest/ is its test stand-in)
internal/web/          panel API (panel/v1) + embedded app (dist/ is a placeholder until web/ exists)
internal/bot/          getUpdates loop, compact admin screens, four-step wizard
internal/worldtest/    tests: real Postgres + nats-server, a fake ممبر and fake bots
```

## Environment

| Name | Meaning |
|---|---|
| `PRODUCT_*` | product/v1 instance variables, set by agentmanager (bot token in `PRODUCT_SETTINGS`) |
| `PROMO_POSTGRES_DSN` | required; the **app** role `promo_app` (not the owner) |
| `PROMO_ENCRYPTION_KEY` | 64 hex characters; seals pairing keys. Without it other bots cannot be connected |
| `TELEGRAM_API_BASE` | optional; another Bot API server |

NATS is required to be useful. Without it the bot runs, says so in the panel
status (`deps: bus`) and on its home screen, and serves nothing.

## Pairing

- Connected bots: promo is the **provider** (`POST /api/links` makes a key; the browser writes it to the bot, then confirms).
- ممبر: promo is the **consumer** (the ممبر's panel makes the key; write it with `PUT /api/links/{address}` here).

## Behaviour worth knowing

- A pause or an end reaches the bots at their next pull, within a minute; every state-change answer carries `effective_within_seconds: 60`.
- The plan lists ads that are active and not past their end date; each bot evaluates windows and dates itself (kit/schedule). Order: priority (high first), then id; at most 20 (the wire limit). The per-bot cap (default 5, setting 0–10) is applied by the bot.
- Invite links: only for running ads whose channel a paired ممبر administers and is healthy in; named `p<ad>b<n>`; asked once per (ad, bot). Otherwise the plain link is used and joins of that ad are not counted.
- Joins are counted per day from the ممبر (absolute values, so a repeated poll changes nothing). The ممبر does not count leaves per link, so "left" is 0.
- Views of channel posts are not counted (not readable through the Bot API).

## Tests

```sh
devstack/check.sh products/promo
```

| Variable | Meaning |
|---|---|
| `PROMO_TEST_OWNER_DSN` | superuser DSN of a throwaway Postgres; each test makes its own database |
| `PATH` | must contain `nats-server` (check.sh adds `devstack/deploy-prod/.build/redesign/natsbin`) |

## Posting through helper bots (and composing a banner in the panel)

A banner that wants premium emoji which the customer's bot cannot post is sent by one of the platform's
helper bots (`platform-contracts/poster/v1`, rules in `memberbot/SPEC-POSTER.md`). It needs NATS,
`PROMO_ENCRYPTION_KEY` (seals the key the service gives this instance) and the feature switch
`helper_posting` (on by default, under banners). With no helper service the feature does not exist and the
bot posts with normal emoji, so a new promo beside an old member bot behaves as before.

In the panel, «ساخت بنر» (`web/src/pages/banners/compose`) writes a post and the bot sends it to the
admin as the preview, which is also the banner's source message (`POST /api/banners/compose`,
`PUT /api/banners/{id}/content`, `GET /api/banners/{id}/file`). «ارسال» (`pages/banners/send`) offers the
bot's own campaigns, a helper, or «بنر را برایم بفرست»; with the switch off only the first is shown. A
channel drops premium emoji without an error, so no screen promises it there.

Install: the platform side first (NATS roles, member bot, panel; `memberbot/README.md`), then
the release's migration job (`promod migrate`: `0010_emoji.sql`, then `0011_helper.sql`), then the new image.

Way back: turn the `helper_posting` switch off (no restart), or run the previous image: both migrations only
add, so the old code ignores them. Do not drop the tables.
