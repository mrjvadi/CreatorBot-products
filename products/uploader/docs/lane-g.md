# Lane G: storage channel, backup, restore

Features: P-50, P-159..P-162, G-10, D-11 (PARITY.md sections 1.10 and 6). Migration `0011_storage_restore.sql`.

## What it is

Three things that share one idea: **a Telegram `file_id` belongs to the token that received it** (UP-05), but
`copyMessage` addresses a *message*, so a copy kept in a channel the bot is an admin of survives a token change,
a restore onto another bot, and an instance migration.

1. **The storage channel** (setting `storage.chat`, default off). Every file an admin attaches is also copied into
   the renter's private channel, and the copy's `(chat_id, message_id)` is kept on the item
   (`code_items.storage_chat_id`, `storage_message_id`, both from 0005). Delivery falls back to that copy.
2. **Backup** — a streamed JSON file (`uploader-backup/2`) of codes, items, folders, locks, plans, settings and
   admins. No gateway keys, no secrets, no files themselves.
3. **Restore** — a transactional import of such a file, with a **dry run first**, that says honestly how many items
   will not be deliverable.

## Migration 0011

Additive only: `restore_runs` (one row per **applied** restore; a dry run records nothing) and `backup_runs`
(one row per file produced, panel or bot), both with RLS `force` + tenant policy + the `uploader_app` grants, and a
`(instance_id, created_at desc)` index. The storage columns and the setting already existed.
Isolation test: `migrations/isolation_test.d/0011_storage_restore.sql`.

## File format (`internal/backup`)

Pure, no database. `Header` (format, instance, taken_at, token_fingerprint, storage_chat, note) then settings,
admins, folders, locks, plans, then codes.

- `Encoder` **streams**: `Begin`, then one `Code` at a time, then `End`. The export therefore has no code cap
  (G-10: the old panel export silently truncated at 500).
- `Parse`/`ParseBytes` read a file back, bounded by `MaxFileBytes` (64 MB).
- `Format1` (`uploader-backup/1`, the old panel-only export) is still **readable**; `Format2` is what is written.
  A v1 file has no folders, no storage refs, and its admin rows use the panel's permission names, so
  `Doc.AdminList` returns nothing for v1 — an admin list is never guessed at.
- `SettingTravels`/`FilterSettings` keep runtime-only and secret-looking keys out of a backup.

## Store

| File | API |
|---|---|
| `store/backup.go` | `WriteBackup(ctx, w, BackupMeta) (BackupStats, error)` — one `repeatable read, read only` transaction, codes paged 200 at a time; records a `backup_runs` row. `BackupRuns(ctx, limit)`. |
| `store/restore.go` | `Restore(ctx, *backup.Doc, RestoreOptions) (RestoreResult, error)`; `RestoreRuns(ctx, limit)`. |
| `store/storage_refs.go` | `StorageChat`, `SetStorageChat` (0 = off), `StorageStats`, `SetItemStorage`, `ClearItemStorage`, `UnarchivedItems`. |

`RestoreOptions`: `Policy` (`skip` or `overwrite` for a slug that already exists), `DryRun` (everything is rolled
back), `Fingerprint` (the running token's, to tell stale items), `By`, `Source` (`panel` or `bot`),
`IncludeAdmins` (the caller has already checked `manage_admins`), `Now`.

`RestoreResult` carries the counts the UI must state **before** anyone confirms: `CodesCreated/Skipped/Overwritten/Invalid`,
`Items`, `ItemsStale` (another token's `file_id`, no copy — these cannot be delivered), `ItemsViaStorage` (another
token's, delivered by copy), `RefsDropped` (a reference pointing outside this bot's storage channel), `StorageAdopted`,
`FoldersCreated`, `LocksAdded`, `PlansAdded`, `SettingsSet`, `AdminsSet`, and up to 50 `Problems{Kind,Ref,Reason}`.

Rows always land in **this** instance whatever the file says (RLS); the file's instance id is information only.

## Bot

`internal/bot/attach_storage.go` — attach step `storage` (order 20, after Lane B's entities): `copyMessage` into the
channel, then `it.Storage = StorageRef{...}`. A failure is logged and the upload still succeeds, because the file is
usable by `file_id` either way.

`internal/bot/deliver_storage.go` — item fallback `storage` (order 10) and delivery step `storage_all`
(stage send, order −150). The copy is used only when the `file_id` is dead (`IsBadFileID`) or the item is another
token's; never on 403 (blocked) or 429 (rate limit), which would fail a copy too. When *every* item of a code is
another token's but has a copy, the whole delivery goes by copy, albums kept together with `copyMessages`.
A reference whose message is gone is forgotten (`ClearItemStorage`), so the panel does not claim "stored".
The bot copies only from the channel it is configured with.

`internal/bot/cmd_storage.go` — `manage_settings` commands:

| Command | Does |
|---|---|
| `/storage` | the channel, item counts, and the two warnings (items with no copy from another token; copies in another chat) |
| `/storage <chat\|@name>` | switch it on, **only** after `BotRights` says the bot is an admin that may post (fail closed when the host wired no rights check) |
| `/storage sync` | copy items uploaded before it was on (`internal/storagesync`) |
| `/storage off` | stop copying; existing references stay in place |
| `/backup` | the file as a document (bot limit 20 MB; above it, the panel) |
| `/restore [admins]` | send the file → **preview** → confirm `skip` / `overwrite` / cancel. `admins` needs `manage_admins`. |

The restore confirmation callback prefix is **`rst:`** (`rs:` is Lane D's resend button).

`internal/storagesync` — `Run(ctx, st, snd, chat, fingerprint, pause)`, at most `MaxPerRun` (150) items per run,
`Result{Copied, Failed, Remaining, RetryAt}`. The bot's `/storage sync` and the panel's button both call it, so they
cannot drift.

`internal/tgfiles` — the three Bot API calls the shared SDK does not have: `SendDocument` (multipart from memory),
`Download` (`getFile` + fetch, bounded, `ErrTooLarge`), `BotRights` (`getChatMember` with `can_post_messages`:
`Rights.OK()`, `Reason` ∈ `not_found` / `private` / `not_admin` / `cannot_post`). A request URL contains the token,
so no error from this package ever carries the transport's text. **SDK candidates**: these three belong in
platform-sdk-go once another product needs them.

## Panel API (`internal/web/backup.go`, permission `manage_settings`)

| Route | Body | Answer |
|---|---|---|
| `GET /api/settings/storage` | — | `{chat, stats:{items,with_copy,without_copy,foreign_without_copy,foreign_with_copy,other_chat}, can_check_rights, can_sync}` |
| `PUT /api/settings/storage` | `{chat}` (0 = off) | `{chat, title}` or 400 `{error, reason}` with the refusal reason from `BotRights` |
| `POST /api/settings/storage/sync` | — | `{copied, failed, remaining, retry_after_seconds}` |
| `GET /api/backup` | — | the file, `Content-Disposition: attachment`, streamed |
| `POST /api/restore/preview` | multipart `file`, `policy` (optional, default `skip`) | the restore view, `applied:false` |
| `POST /api/restore` | multipart `file`, `policy`, `admins` | the restore view, `applied:true` |
| `GET /api/backup/history` | — | `{backups:[...], restores:[...]}` |

The old `GET /api/backup` handler (`internal/web/backup.go`, its own `uploader-backup/1` shape, `Codes(ctx, 500)`)
is **replaced** by this one, so the panel and the bot produce the same file and a restore reads it back.

A restore's counts (`items`, `items_stale`, `items_via_storage`) cover only the codes it creates or overwrites, so a
dry run under `skip` says nothing about the items of a code that already exists. A preview therefore takes the
policy too, and the page asks for one preview of each so both of its confirm buttons carry their own true numbers
(D-11). The bot's `/restore` preview does the same with two dry runs over the document it already holds.

Restore is two uploads of the same file: the browser still holds it, so the preview needs no server-side session.
`POST /api/restore` refuses `admins=1` unless the admin holds `manage_admins`, and a file over `backup.MaxFileBytes`
is refused rather than truncated.

The rights check reaches the panel as `Options.Ext[web.ExtBotRights]`; `/storage sync` uses the Messenger when it is
a `storagesync.Sender`. Without either, the route says so instead of pretending (`can_check_rights`, `can_sync`).

## Panel page (`web/src/pages/backup/`)

One page, «پشتیبان و کانال ذخیره», in the Settings group: the storage channel (state, counts, the two warnings,
switch on/off, sync), download, restore (pick a file → the dry-run summary, with the stale-item count stated before
the two confirm buttons), and the history of both.

## Host

`cmd/uploaderd`: `botClient` forwards `SendDocument`, `Download` and `BotRights` to a `tgfiles.Client` built from the
same token and API base, and the panel gets `Ext[web.ExtBotRights]`. Without them `/backup`, `/restore` and
switching the channel on answer "unavailable" rather than failing open.

## Tests

- `store`: a backup of 5 000 codes streams without truncation; restore across tokens leaves items stale unless they
  have a copy; restore onto the same instance is idempotent under `skip`; `overwrite` replaces; a file carrying
  another instance's id still lands only in this instance; `storage_refs` counts and `ClearItemStorage`.
- `storagesync`: the cap and `Remaining`, a 429 stops the run and reports `RetryAt`, a failed item stays unarchived.
- `bot`: `/storage` refuses a chat the bot cannot post in; the restore preview text names the stale items; the copy
  fallback is chosen on a dead `file_id` and never on 403 or 429.
- `web`: the new export is `uploader-backup/2`, the preview changes nothing, `admins=1` without `manage_admins` is
  refused, and `PUT` without a rights checker fails closed.

## ارجاعِ ذخیره هرگز با یک خطا پاک نمی‌شود (۲۰۲۶-۱۲)

«message to copy not found» فقط یعنی این بار نشد (ربات هنوز ادمینِ کانال نیست، کانال عوض شده، خطای موقتِ تلگرام…)، و ارجاع تنها اشارهگر به فایلِ مشتری است. پس:

- تحویل (`deliver_storage.go`) دیگر `ClearItemStorage` صدا نمی‌زند؛ فقط نشانهٔ `<code>:<position>` را می‌زند (ضمنِ تنظیمِ `storage.missing`، بدونِ migration؛ در پشتیبان نمی‌رود) و با کپیِ موفقِ بعدی پاک می‌شود. `StorageStats.MissingCopy` و `stats.missing_copy` در `GET /api/settings/storage` آن را نشان می‌دهند. فراموش‌کردن فقط به دستورِ صریحِ مالک: `POST /api/settings/storage/forget-missing` یا `/storage forget` (فقط نشانه‌دارها).
- تغییرِ `storage.chat` هیچ ارجاعی را نمی‌نویسد/پاک نمی‌کند؛ پاسخِ `PUT` می‌گوید `copies` و `copies_unused` (کپی‌هایی در کانالِ دیگر؛ تا برگشتنِ کانال استفاده نمی‌شوند) و `/storage`، `/storage off` همین را می‌گویند.
- restore دیگر ارجاعِ بیرون از کانالِ فعلی (یا کانالِ خاموش) را دور نمی‌ریزد: نگه می‌دارد (`RefsElsewhere`؛ `RefsDropped` همیشه ۰)، و آن آیتم‌ها در پیش‌نمایش «stale» حساب می‌شوند تا کانال درست تنظیم شود. `overwrite` برای آیتمی که فایل کپی‌اش را نمی‌شناسد، کپیِ فعلی (هم‌`file_unique_id`) را نگه می‌دارد.
- `storagesync` فقط آیتم‌های توکنِ جاری را بدونِ کپی لیست می‌کند؛ فایلِ ربات قدیمی هرگز در حلقه/خطا نمی‌افتد.

## تعویض ربات — پیش‌بررسی

`POST /api/botswap/preflight {token}` (فقط owner، ۶ بار در دقیقه، `Ext[ExtBotProbe]`): با توکنِ کاندید `getMe` و `getChat/getChatMember` می‌زند (توکن ذخیره/لاگ/echo نمی‌شود) و می‌گوید: معتبر؟، username، همان ربات؟ (`same_bot`: چیزی از بین نمی‌رود)، کانالِ ذخیره روشن است و ربات جدید ادمینِ قابلِ ارسال است؟، `files{total,kept,lost,with_copy}`، و قفل‌های کانالیِ بدونِ ادمینیِ ربات جدید. فایل فقط وقتی می‌ماند که در کانالِ ذخیرهٔ فعلی کپی داشته باشد و ربات جدید آن‌جا ادمین باشد. بعد از تعویض، همه‌ی آیتم‌ها اثرانگشتِ قدیمی دارند و با کپی تحویل می‌شوند (آلبوم با `copyMessages`، `protect_content` و کپشن حفظ؛ تست `TestAfterABotSwitchOldFilesAreServedThroughStorage`). username ربات در هر استارت از `getMe` می‌آید و جایی ذخیره نیست.
