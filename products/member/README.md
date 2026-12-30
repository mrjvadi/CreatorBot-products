# member — ربات ممبر

A rented bot the customer makes **admin** in their channels. Their other bots
(uploader, guardian) ask it «این کاربر در این کانال هست؟» over the link bus, so
those bots need not be in the channel. Spec: `SPEC.md`; code rules:
`rules/25-code-quality.md`.

## Layout

```
cmd/memberd/        main (kit/run), serve.go (wiring)
migrations/         0001_member.sql (RLS forced, role member_app, bot_links from kit/link)
internal/admin/     permissions and the rule for admins changing admins (pure)
internal/rules/     M1/M2/M4/M8 decisions as pure functions
internal/settings/  whitelist of owner switches (pure)
internal/texts/     every sentence and button label, Persian (pure)
internal/store/     pgx on kit/pgstore; tenant isolation by RLS
internal/check/     membercheck + join requests + channel rules -> linkv1.CheckResult
internal/events/    chat_member / chat_join_request -> cache, requests, counters
internal/registry/  channel list: registration (M3), loss and recovery (M4), re-check, sweep
internal/bot/       getUpdates loop and the private screens
internal/linkapi/   member.check, member.channels for kit/link's Server
internal/web/       panel API (panel/v1) + embedded app (dist/ is a placeholder until web/ exists)
internal/testdb/    fresh migrated database, real nats-server
```

## Environment

| Name | Meaning |
|---|---|
| `PRODUCT_*` | product/v1 instance variables, set by agentmanager (bot token in `PRODUCT_SETTINGS`) |
| `MEMBER_POSTGRES_DSN` | required; the **app** role `member_app` (not the owner) |
| `MEMBER_ENCRYPTION_KEY` | 64 hex characters; seals pairing keys. Without it other bots cannot be connected |
| `TELEGRAM_API_BASE` | optional; another Bot API server (tests aim it at a fake) |

NATS is required for the bot to be useful. Without `PRODUCT_NATS_URL` (or when
the bus cannot be reached) it keeps running, says so in the panel status
(`deps: bus`) and on its home screen, and answers nothing.

## Tests

```sh
devstack/check.sh products/member
```

| Variable | Meaning |
|---|---|
| `MEMBER_TEST_OWNER_DSN` | superuser DSN of a throwaway Postgres; each test makes its own database |
| `PATH` | must contain `nats-server` (check.sh adds `devstack/deploy-prod/.build/redesign/natsbin`) |

A missing variable fails the test; nothing is skipped silently.

## Notes

- Updates are acknowledged by the next `getUpdates` offset, kept in memory. A
  crash between handling a batch and the next poll replays that batch, which can
  count a join twice; the counters are statistics, not money.
- The panel API is documented by `internal/web/*.go`; the web app is
  `products/member/web` (not written yet).
