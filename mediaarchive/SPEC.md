# آرشیو مشترک پلتفرم (`mediaarchive`) — spec 2026-12-12

Owner chose to complete the PLATFORM shared archive (not the customer archive). Binding: `rules/25-code-quality.md`. History and what exists: `CreatorBotV3/docs/AI_HANDOFF.md` §4 (open tasks 1–5), audit defect 2 in `design-review/bots-guide/` (opt-out leaks through broadcast/search/folders), owner permissions: the owner declared the right to republish every file of the source channel `@Hollywood_Ar`; central group id `-1006025973267`; the private invite link is NOT stored anywhere in code or docs.

## 1. Shape
```
@Hollywood_Ar ──(tgagent account, MTProto: read_messages, click/join/wait for the source bot)──▶ mediaarchive service
mediaarchive ──(tgagent forward_messages)──▶ central group (one message per file)
mediaarchive DB = the CATALOG: asset ↔ group message id + metadata (title, kind film|series, season, episode, quality, size, source post id)
uploader (opted in) ──(NATS svc.v1.archive.catalog, incremental)──▶ builds folders/codes that REFERENCE (group, message id)
uploader delivers an archive file with copyMessage(from group) → the user gets a clean copy (no "forwarded from"), no file_id needed
```
Why references, not file_id: a bot that opts in later cannot read the group's history through the Bot API, but it can copy any message of a chat it is a member of. So late opt-in works from the catalog alone, nothing is re-posted, and the group is not spammed. Live group updates are no longer needed for import (the existing `shared_archive.go` caption-parsing import is replaced; keep its folder/season logic, move it to the catalog path).

## 2. mediaarchive service (new platform service, sibling of memberbot)
- Go, `mediaarchive/` module, binary `mediaarchived`, own Postgres DB `mediaarchive`, NATS role `mediaarchive` (publish `svc.v1.tgagent.call`; serve `svc.v1.archive.*`), tgagent caller id `media-archive` with HMAC like other callers.
- Sources table (one row today: @Hollywood_Ar; more later from the panel), each with: account to use, resume cursor (last processed source message id) for NEW posts and a separate backfill cursor walking OLDER posts, state running|paused, rate (posts/min).
- Pipeline per source post (each step recorded; idempotent; at-most-once for every Telegram WRITE, same pattern as promo `0003_flight`):
  1. read: `read_messages` with min_id / offset_id paging.
  2. classify: (a) the post itself has video/document → that is the file; (b) the post links to a bot deep link `t.me/<bot>?start=<x>` → bot flow; (c) anything else → skip, recorded with reason.
  3. bot flow: send `/start <x>` to that bot, `wait_for_message`; if it asks to join channels → `join` each (only t.me links, limit 5, recorded), `click_button` on its «joined/check» button, wait again; collect the file message(s) the bot sends (albums/multiple episodes allowed); time limit and retries; every bot's behaviour recorded so an operator can see why one failed.
  4. protected content (`noforwards`) → cannot forward: mark `protected`, never try to bypass.
  5. metadata: parse title / film-or-series / season / episode / quality from the post text and the file name (Persian and English patterns, `S02E04`, «فصل ۲ قسمت ۴», year); confidence score; low confidence → REVIEW queue (operator fixes in the panel before it is published to the catalog).
  6. publish: `forward_messages` source/bot chat → central group; store the group message id(s); catalog row becomes visible (`published`).
- Flood waits: obey tgagent's `flood_wait`; global and per-source rate; backoff. Pause on repeated errors and tell the operator once.
- Dedupe: by (source, source message id, file unique id); the same episode twice → keep the better quality, link the other as duplicate.
- Takedown: an asset can be withdrawn (operator or source deleted) → catalog row `withdrawn`, uploaders hide it on next sync.

## 3. Contracts `platform-contracts/archive/v1`
- `svc.v1.archive.catalog` (product → mediaarchive, query): `{since: cursor, limit}` → `{items:[{asset, state published|withdrawn, kind, title, year?, season?, episode?, quality?, group_chat_id, message_ids[], caption, updated_cursor}], next, more}`. Signed by the platform key like sponsor slots (products verify with PRODUCT_PLATFORM_KEY), because the reply tells bots what to send to users.
- Admin (panel → mediaarchive): sources list/create/update/pause/resume/backfill-range, pipeline items list with filters (state, reason), review queue get/fix/approve/reject, withdraw, stats.
- NATS roles: product may publish `svc.v1.archive.catalog`; panel the admin subjects; mediaarchive queue-subscribes and publishes tgagent call. No bot role gets admin subjects.

## 4. Uploader
- Opt-in unchanged in meaning (owner switch `archive.shared.enabled`, host config `UPLOADER_SHARED_ARCHIVE_GROUP`); the publisher id setting goes away.
- Sync loop: when enabled, pull the catalog incrementally every 10 min (and at enable), upsert folders (film → «فیلم‌ها/<title>»; series → «سریال‌ها/<title>/فصل N») and codes whose items are REFERENCES (new item kind `ref`: chat id + message id), withdrawn → disabled. Stable code slug per asset. One owner notice per sync batch («۱۲ فایل تازه از آرشیو مشترک اضافه شد»), never one per file.
- Delivery of a `ref` item: `copyMessage(group → user)` with the bot's own caption/signature rules, protect_content per code setting; copy error → honest «در دسترس نیست» and a log line; never deletes anything.
- Opt-out closes EVERY path (defect 2): delivery, search, folder browsing, inline, broadcast (BroadcastBlocker refuses archive codes when disabled), latest/popular lists, preview. Re-enabling restores them. Tests for each path.
- The bot must be a member of the central group to copy; the panel's shared-archive card shows «ربات عضو گروه آرشیو نیست» with what to do (the platform adds bots to the group; the owner cannot).

## 5. Panel (operator, main panel admin): «آرشیو مشترک»
Sources (state, cursors, rate, last error, pause/resume, backfill «تا تاریخ / تا شمارهٔ پست»), pipeline (counts by state, list with reasons, retry one), review queue (fix metadata, approve/reject), catalog (search, withdraw), live progress. Persian, compact, real data only.

## 6. Not in scope now
Customer archive (`products/uploader/docs/archive-spec.md`); TMDB enrichment (baseProg movies is empty today); adding bots to the group automatically.

## 7. Title groups and whole-post batches (2026-12-12)
- Every item and asset has a `group_key` (`parse.GroupKey`: a series by title, a film by title+year). The review queue and the catalog are served by title (`review.groups`, `review.group.fix|approve|reject`, `asset.groups`); a group fix renames every item at once and merges into an existing group of the same title. Series files with no season and episode are never deduplicated by key, only by file id. Quality is part of an episode's identity: every quality is kept.
- A post is taken whole in one pass: every bot link of the post (≤5, part numbers `link*100+n`), and inside a bot conversation the buttons whose labels read as episode, season, quality or next page are pressed (≤80 files, ≤10 pages, ≤120 presses per link; each press at most once, recorded; an episode already held or queued is skipped). Nothing outside the post's conversation is ever opened. Ready files of one post are forwarded together, ≤10 messages per call.

## 8. Structured posts and variants (2026-12-12)
- tgagent now reports each message's `links` (`[{text,url,offset,length}]`, UTF-16 offsets, text links and plain urls). A post's bot links are its text links, plain urls and url buttons; up to 80 per post (same bound as files per link), each stored on its item as a `hint`.
- A season post is read as rows: the header gives the title («سریال : اصیل ها ⏳ Originals 2018»: both names kept, group key from the English one, year), the season («فصل پنجم / 5», «فصل 5», «S05», Persian ordinals اول…بیستم); each link takes its episode from the nearest «قسمت NN» / «E NN» / «Ep NN» before it on its line, and its variant from its words («زیرنویس» → `sub`, «دوبله» / «دوبله فارسی» → `dub`, else empty). A film post («فیلم : … ⏳ English Year») gives quality and variant per link. The hint beats the file name for what it says; the file name stays the fallback. A hint with a title and (film, or season and episode) is confident (90) and is published without review.
- `variant` is part of an asset's identity like quality (`parse.Key` appends `|sub`/`|dub` only when set, so existing keys are unchanged). The catalog item gains optional `variant`; absent when empty.
- Reprocess: `svc.v1.archive.admin.items.reprocess` queues the items skipped as `no_file_or_bot_link` (one source or all) at step `reclassify`; the worker re-reads each post with `get_message`, classifies it again and stores the links (further links become items of their own). It only reads and only touches skipped items, so no forward, send, join or click is ever repeated.
