# Lane H: user uploads with an admin approval queue

Features: P-91 (queue), P-92 (users upload and get a code), P-105 (menu button). P-93 (auto-approve) is **not built, by the
owner's decision** (D-03b): every file is looked at by an admin. Migration `0012_uploads.sql`. This doc covers the backend and
the HTTP API and the panel page (section "Panel").

## What it is

An opt-in feature (setting `uploads.on`, **default off**). A user who is not an admin sends a file to the bot; it waits in a
queue. An admin approves it (a code is made, the uploader is told the code) or rejects it (the file is removed). While the
setting is off the message hook does nothing and a user's media behaves exactly as it did before this lane.

Risks the design answers (D-03b): the bot becomes a free file host (a daily cap, a size cap, a bounded queue, a ban that
stops only uploading), illegal content (mandatory approval, no bulk approve, rejection deletes the file), the renter's token is
the one reported (nothing is published without an admin).

## Decisions and their consequences

| Decision | What it means in the code |
|---|---|
| Opt-in, default off | `upload.Defaults()`: off, 5 a day, 50 MB. A key never written reads as default. A backup/restore never carries `uploads.*` (`backup.runtimeOnly`), so a restore cannot switch uploads on. |
| Mandatory approval | There is no code path from a submission to a code except `Store.ApproveUpload`. No `auto_approve` setting, no bulk route. |
| Daily cap and size cap | `uploads.daily_cap` (1..100, default 5), `uploads.max_mb` (1..2000, default 50). The day is the **UTC date** of the injected clock. |
| Upload-only ban | Table `upload_bans`, separate from `users.banned_at`. A barred person is still served by the bot; a fully banned user is stopped earlier by `admit` and also here. Barring does not touch requests already waiting. |
| Rejection is final | Reject clears `file_id` (kept: the row, `file_unique_id`, caption, reason, who and when). With no file_id there is nothing to approve, and the schema agrees: `CHECK (status <> 'rejected' OR file_id = '')`. A rejected request **cannot be re-approved**; the person has to send the file again (which is allowed: only a *pending* copy blocks a resend). Rejection does **not** refund the day's quota. |

Other decisions the brief left open: stickers are refused (`upload.SupportedKind`: not shared by code, no caption), every other
kind the bot can deliver is accepted; the queue is `QueueMax = 500` (a const); the code made by an approval is **created by the
approving admin** (`created_by`) and titled with the first line of the caption (else its slug), enabled, with the instance's new-code
defaults (`ApplyNewCodeDefaults`) and the instance's code prefix.

## Migration 0012

`upload_requests`, `upload_quota`, `upload_bans`, each with `enable` + `force row level security`, the `<t>_tenant` policy and the
`uploader_app` grants. No foreign keys: a request keeps `code_id`/`code_slug` as plain text, so deleting the code later neither
blocks nor rewrites history. CHECKs make the guarantees part of the schema: pending has a file_id and no decision; approved
names its code; rejected has no file_id; `reject_reason` is one of `'' spam inappropriate duplicate other` and only on a rejected
row; `file_size > 0` (an unknown size is not a row). A partial unique index `(instance_id, telegram_id, file_unique_id) where
status = 'pending'` is the dedupe. Indexes serve the pending queue and the history tabs.

Isolation test: `migrations/isolation_test.d/0012_uploads.sql`.

**Ordering.** There is no migration runner or `schema_migrations` table: migrations are plain files applied in file-name order
(`for f in migrations/0*.sql`), so 0012 sorts before the existing 0013 on a fresh database, and the isolation files run in the
same order. 0012 needs only `uploader_current_instance()` from 0001 and does not reference 0013 (or any table), so it can be
applied before or after it on an existing database. README line 428 uses `migrations/000*.sql`, which would **miss 0010 and
later**; use `0*.sql`.

## The pieces

| Layer | Where |
|---|---|
| Vocabulary (pure) | `internal/upload/upload.go`: settings and bounds, `Request`, `Ban`, reasons, kinds, `Day`, the errors |
| Decisions | `internal/upload/service.go`: `Service.Approve/Reject/Preview` and `Render` (the lane's texts). The bot's buttons and the panel's routes both call it |
| Store | `internal/store/uploads.go` |
| Bot | `internal/bot/uploads.go` (hook, callback route `uq:`), `user_menu.go` (button) |
| API | `internal/web/uploads.go` |
| Texts | `internal/texts/texts.go`: 12 `text.upload_*` keys and the menu button `upload` |
| SDK | `platform-sdk-go/tg`: `FileRef.FileSize` (see below) |

### Store (the three things that must be atomic)

* `SubmitUpload`: **one transaction**. A per-instance advisory lock serialises submissions (that makes the queue limit exact;
  the quota statement is atomic without it). Then: dedupe on `(person, file_unique_id)` among pending (reports `Duplicate`,
  **takes no quota**); queue size (`upload.ErrQueueFull` at 500 pending); the quota unit
  `insert .. on conflict .. do update set count = count + 1 where count < cap returning` (no row: `upload.ErrQuota`); then the
  insert. A refusal leaves nothing behind, including quota. The first upload of a person's day also prunes quota rows older than
  30 days.
* `ApproveUpload`: one transaction: the claim `update upload_requests set status = 'approved', code_id, code_slug, decided_* where
  id = $1 and status = 'pending' and token_fingerprint = $running returning ..`, the code and its one item (`writeCode`, the same
  writer Lane G's restore uses), and the `upload.approve` audit row. Nothing matched means: no such request (`ErrNotFound`),
  already decided (`*upload.DecidedError` carrying the request, so the loser sees who decided), or still pending, which can only
  mean another token (`upload.ErrWrongToken`; the request stays pending, no code is made). A slug collision is retried.
* `RejectUpload`: the same claim, sets `file_id = ''`, the reason, an `upload.reject` audit row.
* Bans: `BanUploader`, `UnbanUploader`, `UploaderBanned`, `UploadBans`; each change is audited (`upload.ban`, `upload.unban`).
  Settings: `UploadSettings`, `SaveUploadSettings` (audited as `uploads.settings`).

### What the service does around a decision (best effort, outside the transaction)

* **Storage channel.** At approval time there is no source message to `copyMessage` from (the user's message is long gone), so
  the file is sent into the storage channel **by its `file_id`**, exactly as `/storage sync` does (`SendFileOpts` with the caption
  entities), and the returned message becomes the item's copy (`SetItemStorage`). Only when `storage.chat` is on and the
  Telegram value can `SendFileOpts`. A failure is logged; the approval stands. (Anything missed is still picked up by
  `/storage sync`, since the item is "unarchived".)
* **Tell the uploader** the code (and the deep link when the bot's username is known), or the rejection with its reason. A
  failed send (blocked bot) is logged and never undoes the decision.

## Bot

**Hook** `uploads` (message hook, order 60), for media from **non-admins** only. An admin's media is left alone (it goes through
`/attach` before the hooks run). Refusals in this order, each with a clear fa message and each consuming the message:

1. uploads off: **silent** (the hook returns false; nothing happens);
2. fully banned from the bot (`msgBanned`);
3. barred from uploading;
4. a kind we do not take (sticker);
5. size: `file_size` over the cap, or **absent/zero (fail closed)**. Telegram's field is optional on every media kind, so every
   kind is checked the same way;
6. the instance-wide locks: the library's mandatory chats and the platform's sponsored ones are applied with the same evidence
   and the same gate as redeeming a code (`collect` + `gate.Decide` on a stand-in code with no gates of its own). The person gets
   the join buttons, without the "I joined" row (that one redeems a code), and sends the file again;
7. the store: duplicate ("already waiting", no quota), queue full, daily limit;
8. accepted: the uploader is told it was received, and the admins are pinged.

**Pings.** The owner and every admin holding `manage_codes` (at most `upload.PingMax` = 20 per request) get the request with
**Approve / Reject / Preview** buttons. When more than `upload.PingBelow` = 20 requests are pending, **no ping is sent**: the panel
holds the queue and a flood would run into Telegram's ~30 messages a second. One failed send does not stop the others; a 429 stops
the round; a failed ping never fails the upload.

**Buttons** (`RegisterCallback("uq:", Callback{Perm: ManageCodes})`, permission checked server side before the handler; anyone
else gets a silent acknowledgement): `uq:a:<id>` approve; `uq:r:<id>` shows the reason picker; `uq:x:<s|i|d|o|n>:<id>` rejects with
spam / inappropriate / duplicate / other / none; `uq:b:<id>` back; `uq:p:<id>` preview (the file, in the admin's own chat; not a
delivery). Two admins pressing at once: one wins, the other's message is edited to "already decided: approved/rejected, by <id>".
A file from another token: a toast says it cannot be sent and the request stays pending (reject it instead).

**Albums.** Each message of an album is its own request (and takes one unit of quota). The uploader gets one reply per album and
answer, not one per file.

**Menu (P-105).** `texts.Buttons` has a new `upload` button (`📤 ارسال فایل`, editable label, on by default) that is **shown only
while `uploads.on` is set**. Pressing it answers with the prompt (the daily and size limits filled in). The menu itself stays off
until the renter turns it on, as before.

**Texts.** All user-facing strings are editable (Lane D): `text.upload_prompt`, `_received`, `_duplicate`, `_banned`, `_kind`,
`_too_big`, `_no_size`, `_quota`, `_full`, `_join`, `_approved`, `_rejected`. Their defaults are fa and may carry `{cap}`, `{mb}`,
`{code}`, `{link}`, `{reason}`, which `upload.Render` fills in; a renter's override is plain text (escaped) and may use the same
placeholders. The admin-facing ping and button texts are constants.

## API (`internal/web/uploads.go`)

Routes exist only when the store implements `uploadWebStore` (`*store.Store` does; a build-time assertion guards it). Identity,
the `{error}` shape and `require` are the other routes'. Where the page must tell cases apart there is also a stable
`reason`. There is **no bulk approve** and no route that approves without an id.

| Route | Permission | Request | Answer |
|---|---|---|---|
| `GET /api/uploads?status=pending\|approved\|rejected&cursor=` | manage_codes | `status` defaults to `pending`; `cursor` is the previous `next` | `{enabled, status, pending_total, items:[uploadView], next}` (`next` is `""` on the last page; 50 per page, newest first) |
| `POST /api/uploads/{id}/approve` | manage_codes | none | `{request, code:{id,slug}, archived, archive, notified}`; `archive` is `off`, `ok` or `failed`, and only `failed` is a warning |
| `POST /api/uploads/{id}/reject` | manage_codes | `{reason}` optional; `""`/absent/no body = none, else one of `spam inappropriate duplicate other` | `{request, notified}` |
| `POST /api/uploads/{id}/send-me` | manage_codes | none | `{sent:true}` |
| `GET /api/uploads/settings` | manage_settings | | `{on, daily_cap, max_mb, min_daily_cap, max_daily_cap, min_max_mb, max_max_mb, queue_max}` |
| `PUT /api/uploads/settings` | manage_settings | `{on?, daily_cap?, max_mb?}`, an absent field keeps its value | the same view |
| `GET /api/uploads/bans` | manage_users | | `{bans:[{telegram_id, banned_by, reason, created_at}]}` |
| `POST /api/uploads/bans` | manage_users | `{telegram_id, reason?}` (reason at most 200 chars) | 201 the ban |
| `DELETE /api/uploads/bans/{telegram_id}` | manage_users | | 204, or 404 |

`uploadView`: `{id, telegram_id, name, username, kind, size, caption, status, reason, code_slug?, decided_by?, decided_at?,
created_at, can_preview, foreign_token}`. `name`/`username` are what Telegram told us when the file was sent (either may be
empty). `can_preview` is false once rejected. `foreign_token` means approving would be refused (`wrong_token`). The file id is never
exposed.

Errors: 400 `bad_id | bad_status | bad_cursor | bad_reason | bad_settings`; 403 (permission); 404 `not_found`; **409
`already_decided`** (body also carries `request`, so the page can say who decided), 409 `wrong_token`, 409 `gone` (preview of a
rejected file), 409 `blocked` (the admin has not pressed Start in the bot); 501 `not_available` (no file sender wired); 502
`send_failed`.

## Backup

`upload_requests`, `upload_quota` and `upload_bans` are **not** in a backup: they are a queue and a counter, not catalogue. An
approved upload is an ordinary code and travels with the codes; a pending request does not survive a restore. `uploads.*`
settings are runtime-only too (not backed up, not restored).

## Audit

Every decision and change is an audit row (Lane D's `audit_log`): `upload.approve` (target the slug), `upload.reject`
(target the request id, reason in detail), `upload.ban`, `upload.unban`, `uploads.settings`. Approve and reject write theirs in the
same transaction as the decision.

## Limits to know

* An album is N requests and N units of quota.
* The UTC day, not the renter's local day, bounds the daily cap.
* Telegram's `file_size` is optional; a file sent without it is refused rather than guessed.
* The bot cannot see inside a file: the admin looks (Preview) and decides. Rejecting does not report or ban anyone by itself; the
  upload ban is a separate button/route.
* A request from before a token change cannot be approved (its file_id is dead); reject it.

## SDK change

The shared `platform-sdk-go/tg.FileRef` had no size, which would have made every upload "unknown size" and refused. It now has an
optional `FileSize int64` (`json:"file_size,omitempty"`, 0 = not told) and a test. It is backwards compatible with every user of
`FileRef`. platform-sdk-go is a sibling module without git here, so this edit sits uncommitted in that tree.

## Tests

* `store` (real Postgres, two instances): off by default and settings bounds; the quota atomic under 24 concurrent uploads and
  repeated races at cap-1; the next UTC day; the duplicate takes no quota; the 500-queue limit, refused uploads take no quota;
  8 concurrent approvals give one code and seven `DecidedError`s; replay is a no-op; approval refused on another token (nothing
  created, still pending); reject clears the file and is final (re-approve, re-reject, resend); approve vs reject racing leaves
  exactly one outcome and never an approval without its code; paging; upload bans separate from bot bans; RLS isolation including
  quota.
* `bot` (real store, fake Telegram): disabled by default and silent; the happy path with pings and buttons; admin media does not
  hit the hook; banned and upload-banned users refused; kinds and sizes including an unknown size for four kinds; instance-wide
  locks; the daily limit, duplicate and next day; an album is one reply; the 500 limit; pings stop above 20 and one failed send
  does not stop the rest; only `manage_codes` can press the buttons; second press says who decided; reject with a reason; another
  token; preview; the menu button only while on; editable text and placeholders; storage copy best effort; a failed notify never
  rolls back.
* `web` (fake store): each route and the permission matrix, no bulk route, queue order/paging/names/pending total, approve,
  409 replays, wrong token, reject reasons and finality, send-me, settings validation and partial updates, bans.
* `upload`, `tg`: settings, bounds, the UTC day, kinds, reasons, `Render`, `FileSize`.

## Panel (`web/src/pages/uploads/`, route `#/uploads`, group content, label «آپلود کاربران»)

Built 2026-11-06. The page spec and audit: `panel/design-system/bot-platform-console/pages/uploader-uploads.md`. The route
is `anyPerm: codes | settings | users`; the page shows each of its three sections only to an admin who holds that permission.

* **Queue** (`codes`): status tabs (waiting, approved, rejected) with the waiting count; a card per request (kind, size, age with the
  Jalali date in its tooltip, name or "no name", `@username`, id, caption clamped to three lines with a toggle). Actions: «ارسال به من»,
  «تأیید» (the one primary), «رد» (outline, pushed to the other end). Reject opens a dialog with the reason select that says plainly it is
  final and the file is removed. After a decision the row leaves, focus goes to its neighbour (or the list heading), and a status strip
  shows the new code with a link to `#/codes/<slug>`; a failed `notified`, or `archive` = `failed`, is a warning line in that strip. `foreign_token` rows
  show a warning and Approve is `disabled` with `aria-describedby`; their preview button is hidden. `already_decided` reloads and names who
  decided, `blocked` tells the admin to press the start button in the bot. Uploads off: a notice at the top that links to the switch.
  **No bulk approve, no select-all.** «بیشتر» follows `next`.
* **Settings** (`settings`): the switch (turning it on opens the warning dialog; the toggle itself never saves "on"), daily cap and size
  fields validated against the bounds the API returns, the queue limit as text.
* **Bans** (`users`): add by numeric id with an optional reason, list, remove behind a confirm (a 404 on remove is treated as done).
* Files: `api/uploads.ts` (own fetch wrapper: the page needs `reason` and the `request` of `already_decided`, which `call()` drops),
  `i18n/uploads.ts`, `pages/uploads/{Uploads,Queue,Settings,Bans}.tsx`, `format.ts` (sizes, Jalali via `jalali.ts`, relative age), `uploads.css` (prefix `up-`).
* Dev harness: `cmd/paneldev/seed_uploads.go` (55 waiting incl. one foreign token, one with no name, one long caption; 3 approved, 5
  rejected, 2 bans, uploads on). Apply `migrations/0012_uploads.sql` to the dev database first.
* Dashboard: `/api/stats` carries `pending_uploads` (and `uploads_on`), filled only for admins with `manage_codes`; the page shows a pill linking to `/uploads` when the count is above 0.
