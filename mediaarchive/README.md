# mediaarchive (`mediaarchived`)

The platform's shared media archive. It reads a source channel through a tgagent
account, forwards every file once into the central group and serves the catalog
that opted-in products build their codes from. Spec: `SPEC.md`; contract:
`platform-contracts/archive/v1`.

## Pipeline

read (new posts by cursor, older posts by a backfill cursor) → classify (file /
bot deep link / skip with reason) → fetch (bot flow: `/start x`, join the
channels it asks for, press its check button, collect the files) → metadata
(`internal/parse`, pure; below 65 confidence the item waits in review) → publish
(`forward_messages` to the group, catalog row, next cursor).

Every Telegram write (send, join, click, forward) is marked in flight in the
database first. A write that fails with a timeout or a broken transport, or whose
mark is found after a crash, is never repeated: the item becomes `uncertain`, the
source's `last_error` says so once, and only an operator's retry releases it.
Flood waits are obeyed (source paused until the time passes); five failures in a
row pause the source. Private invite links are used from memory and never stored
or logged.

## Environment

| Variable | Meaning |
|---|---|
| `MEDIAARCHIVE_DSN` | Postgres DSN of the `mediaarchive` database (owner role: the service migrates at start) |
| `NATS_URL` + the usual `NATS_NKEY_SEED[_FILE]`, `NATS_INBOX_PREFIX=_INBOX.mediaarchive` | bus identity, role `mediaarchive` |
| `PLATFORM_PRIVATE_KEY` or `PLATFORM_PRIVATE_KEY_FILE` | Ed25519 seed (64 hex chars), the same key ads signs sponsor slots with; products verify with `PRODUCT_PLATFORM_KEY` |
| `TGAGENT_CALLER_ID` (default `media-archive`), `TGAGENT_CALLER_KEY[_FILE]` | the caller identity tgagent knows |
| `ARCHIVE_GROUP_CHAT_ID` | numeric id of the central group |
| `SEED_SOURCE_HANDLE`, `SEED_SOURCE_ACCOUNT` | optional: create the first source (`@Hollywood_Ar`, `acc-test-1`) when there is none |
| `HEALTH_ADDR` (`:8093`), `INSTANCE_ID`, `LOG_LEVEL` | |
| `FLOW_TIMEOUT`, `POLL_EVERY`, `GLOBAL_GAP` | optional durations (defaults 4m, 1m, 2s) |

## What the operator must configure elsewhere

1. tgagent account policy: `media-archive` in `callers`; `write_allow` must contain
   the central group id, every source bot username (`@MovieBot`, for `/start`),
   and every private invite as `+hash` the bots may ask to join (otherwise the
   item fails with `join_refused_by_policy`).
2. The account must be a member of the central group and of the source channel.
3. Every uploader bot that opts in must be a member of the central group.
4. NATS: deploy the generated `mediaarchive` role; the panel role carries the admin subjects.

## Tests

`devstack/check.sh mediaarchive` (needs `MEDIAARCHIVE_TEST_OWNER_DSN`, exported by the script).
There are no tenants in this schema (one platform archive), so the two-tenant rule
is covered by a two-source isolation test.
