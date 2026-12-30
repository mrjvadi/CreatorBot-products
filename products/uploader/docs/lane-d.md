# Lane D: discovery, user menu, texts, bulk tools, small user features

Features: P-18, P-45, P-46, P-47, P-49 (start buttons), P-51, P-86, P-87, P-100..P-110, P-113..P-115, P-117, P-119 (as buttons), P-150..P-153, G-11, G-15, G-18. Migration 0009.

Owner decisions applied: no fake counters (every number is a real row count); like/dislike default OFF; lists default OFF and show ungated codes only (UP-04); the report button fans out to admins holding the right permission.

## Migration 0009_discovery.sql
- `code_votes` (one row per person per code, value +1/-1, composite FK to codes, cascade).
- `reports` (code_id + copied code_slug so history survives deleting the code; unique partial index: one OPEN report per person per code; handled_by/at/action CHECKs).
- `audit_log` (append-only: the app role has SELECT and INSERT only).
- `deliveries.counted boolean default true` + index `deliveries_by_time`. "Reset downloads" flips `counted` to false: the per-user limit is given back, the history and stats stay. **Shared-file edit:** `store.Deliveries` now has `and counted`.
- RLS forced on all three new tables. Isolation test: `migrations/isolation_test.d/0009_discovery.sql` (re-runnable; leaves one append-only audit row by design).

## Texts (whitelist in `internal/texts`)
Keys: `welcome`, `text.help|support|not_found|bad_code|not_member|password|limit|expired|entitlement|unavailable|try_later|cannot_verify|banned|paused|throttled|under_file|menu|search_prompt|search_empty|list_empty`, `menu.on`, `menu.<newest|popular|top|search|help|support>.label|on`, `start.buttons`, `inline.on`, `buttons.like|report|resend|count`, `spam.delay_s`. Anything else is rejected (400 in the API, "not found" in the bot). Validation is one function shared by bot and panel; menu labels must stay distinct. Overrides are plain text and are HTML-escaped when sent (except `welcome`, which keeps Telegram HTML as before). Reset deletes the override. Lane B's `warn.*` and signature are not here; the page links to Settings. `text.entitlement` is the key Lane P customises. A test fails if a default in `texts` differs from the bot's constant.

## Bot
Commands (public: `/newest /popular /top /search` - answer "unknown command" while switched off). Admin: `/text [key [value] | reset key]` (settings), `/bulk protect on|off | autodel <seconds>|off | delete-all` (manage_codes), `/resetdl <user> [code] | all` (manage_users), `/reports [all]` (manage_codes), `/audit [n]` (manage_admins). Callbacks: `dl:` (open a list/search result: full gate), `vu:` `vd:` `rs:` `rp:` (under-file), `ra:` (report actions, manage_codes; ban needs manage_users).
- Menu: reply keyboard sent with /start when `menu.on` and a `MenuSender` exists (see SDK note); with start buttons the keyboard rides a second message. Buttons are found by their (customisable) label.
- Under-file buttons: StageAfter step `buttons`, Order 200, a separate message after the files (albums cannot carry reply_markup); its id is appended to `Delivery.Sent` so auto-delete removes it. Vote/report/resend require that the person was actually handed the code; unknown slug and "not received" answer identically. Download count shown = delivery log count (+1 for the delivery being recorded right after).
- Lists: newest, popular (last 7 days), top (all time), ungated only, popular/top skip codes nobody received. Hidden while Lane C's mandatory library lock is on (same check as inline search). Search matches slug, title, captions and media words, ungated only.
- Throttle: StageBefore step `spam`; `Throttle` interface implemented by `RedisState.Allow` (INCR with TTL); in-memory fallback. Fails open. Admins exempt.
- Bulk: pending kind `bulk_confirm`; the admin must type `PROTECT n`, `AUTODELETE n`, `DELETE n` or `RESET n` (n = rows touched, rechecked inside the transaction). Permission rechecked at confirm. Audit row written in the same transaction.

## API routes
`GET|PUT /api/texts`, `DELETE /api/texts/{key}` (settings); `GET /api/tools`, `POST /api/tools/protect|autodelete|delete-all` (codes), `POST /api/tools/reset-downloads` (users); `GET /api/audit` (admins); `GET /api/reports`, `POST /api/reports/{id}/handle` (codes; ban also users; 409 if already handled); `GET /api/users/{id}/deliveries`, `POST /api/users/{id}/reset-downloads` (users).

## Panel pages and states
1. `#/texts` Texts and menu (settings): Messages (editable rows, default shown under each, Reset, "Changed" pill), Menu keyboard (master switch, per-button label + switch + reset, live preview), Buttons under the welcome, Small features (switches, spam seconds), sticky Save bar with "Unsaved changes", link notice to Settings for delivery texts. States: loading skeleton, error, saved toast, validation error notice, menu-off dimmed.
2. `#/tools` Bulk tools (codes): count tiles; four cards (forward lock, auto-delete, reset downloads [users only], delete all [danger border]); each with typed phrase input, buttons disabled until it matches. States: loading, error+retry, nothing-to-change, wrong-phrase server error, success toast.
3. `#/reports` Reports (codes): Open/All toggle, list with Dismiss / Delete code / Ban reporter (users perm) behind a Confirm. States: loading, error, empty (open / all), handled pills.
4. `#/audit` Audit log (admins): newest first, "Older rows" paging. States: loading, error, empty.
5. Members page: new slot `pages/members/slots.tsx`, contribution `slots/downloads.tsx` adds a "Downloads" button per member: dialog listing codes received (counted / received), per-code Reset and Reset all with Confirm. States: loading, error, empty.
Strings: `web/src/i18n/discovery.ts`.

## Shared files edited (minimal)
- `internal/bot/bot.go`: `reply()` first line `text = b.overrideText(ctx, text)`; `handleInline` also returns nothing when `inline.on` is off; import `texts`.
- `internal/bot/admin.go`: `/start` calls `b.sendWelcome` (URL buttons + menu) instead of `b.reply`.
- `internal/store/store.go`: `Deliveries` counts `and counted`.
- `cmd/uploaderd/main.go`: `bot.New(bot.WithMenu(client, cfg.BotToken, apiBase), ...)`.
- `web/src/pages/members/Members.tsx`: renders the `actions` slot.

## SDK helpers that should move to platform-sdk-go
`tg.Client.SendMessage` only takes an inline keyboard. `internal/bot/replykb.go` (`MenuSender`, `WithMenu`) posts `sendMessage` with a `ReplyKeyboardMarkup` itself (errors carry no URL/token). It belongs in `tg` as a `ReplyMarkup any` option.

## Tests
Bot (real Postgres): ungated-only lists, real counts, mandatory-lock hiding, search (caption/media word/gated excluded), menu + start buttons, text override + escaping + reset, whitelist rejection, inline switch, no buttons by default, vote toggle/switch/take-back, 20 concurrent voters, resend limit, report fan-out permission filter and single fan-out, report action permissions/run-once/audit, throttle (admin exempt, window), bulk permission/typed/stale phrase/audit, reset downloads keeps history. Store: listings, cross-instance, wrong phrase. Web: routes, whitelist/atomic batch, default next to override, typed phrase, report once. Unit: `texts`, `bulk`, default-drift guard.

## Known limits
- Turning the menu off does not remove keyboards already on users' screens (needs `remove_keyboard` on a message to each user).
- The "I joined" inline button label is not editable. Upload button (P-105) is Lane H; `texts.Buttons` is the list to extend.
- `/get_<code>` links (P-119) are replaced by inline result buttons. Reset of downloads does not reset a Lane B global cap if that counts raw delivery rows.
- Audit rows exist for this lane's actions; other lanes may call `Store.WriteAudit`.
- Sponsor (platform) slots are not part of the listing check, same as inline search.
