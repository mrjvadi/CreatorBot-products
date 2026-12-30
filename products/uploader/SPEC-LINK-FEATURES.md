# Four link features (approved by the owner, 2026-12-22)

Source: IDEAS-2026-12.md rows 1, 2, 3 and 6. Everything stays inside Telegram: a file goes in, a `t.me/<bot>?start=…` link comes out.
Not in this work: referral reward, ad-link access, discount codes, favourites, file requests, scheduled release, fake views/likes.

Common rules: rules/25-code-quality.md. Migrations are expand-only and the released 0.2.0 binary must keep working on the new schema. Every new table has forced RLS, composite keys with instance_id, and a two-tenant test. Every feature works in the bot AND in the web panel. All user-facing texts go through the texts registry (`internal/botcopy`) so the owner can edit them. Each feature is off or absent by default: an instance that touches nothing behaves as in 0.2.0. Backup and restore carry the new owner data (old backup files still restore).

## F1 — lock by join request (lane L, migration 0025)
- A chat lock gets a switch "a join request is enough". Only for a chat with no public username, and only when THIS bot is an admin there with the invite-users right (Telegram sends `chat_join_request` to nobody else). Otherwise refuse the switch and say why.
- The join button then uses an invite link the bot makes with `creates_join_request`.
- `chat_join_request` for such a chat is stored (chat, person, time). In the gate the person passes that lock if they are a member OR have a stored request. All other gates are unchanged. No row and no membership answer = not passed (fail closed).
- The row is removed when the person joins and later leaves, or is banned. Telegram does not report a declined or withdrawn request, so such a person keeps passing; say this next to the switch.
- A request is not a join: it never counts toward the member cap or the joined numbers. Show "requests" as its own number.
- The bot never approves or declines requests.

## F2 — one link from a range of channel posts (lane I, migration 0027)
- The admin forwards the first and the last post, or pastes their links (`t.me/name/12`, `t.me/c/123/12`). Same channel, first ≤ last, at most 200 message ids.
- Before anything is read: this bot is an admin of that channel, and the person asking is an admin of it too (getChatMember, fail closed). Holding manage_codes here is not permission to pull another person's channel.
- A bot cannot read history. Each post is brought in with forwardMessage, which returns the full message (check the facts against the official Bot API docs and add them to BOTAPI_FACTS.md). Target: the storage channel when one is set (that forward is then the item's storage copy), otherwise the admin's own chat, removed afterwards.
- Posts without a file, deleted posts and service messages are skipped and counted. A channel with protected content is refused with a clear reason.
- The admin picks: all in one code, or one code per post (an album is one post). Caption and formatting are kept.
- It is a job in the database: survives a restart, continues from the next id, never imports a post twice, obeys Telegram's rate limits and retry_after, shows honest progress, can be cancelled. One running job per instance. The end report says how many were imported, skipped and failed.

## F3 — automatic grouping (lane I)
- Setting, off by default: "group files that arrive together", with a window of 5–60 seconds (default 10), counted from the last file.
- When on, files an admin sends without being asked are collected and answered with ONE message after the window, not one per file. The collection is stored in the database so a restart loses nothing.
- A pure package reads file name and caption: title, season/episode, quality (480p, 720p, 1080p, 2160p/4K, x265/HEVC as extra), including Persian and Arabic digits and «قسمت/فصل». Unknown stays unknown, never guessed.
- The message proposes groups (same title and episode in different qualities = one code, ordered by quality) and offers: as proposed, all in one code, one code each, cancel. Nothing is made without a tap.
- An album is never split. The explicit upload flow («آپلود جدید», add files) is unchanged.

## F4 — several links per code (lane L, migration 0026)
- A code can have extra links, each with a name (e.g. «کانال اول»), on/off, optional expiry and optional limit of people. Payload: random, unguessable, not derived from the code.
- The code's own link keeps working. A code option "only through named links" closes it, with a warning that links already shared stop working. Without that option revoking a link does not hide a code whose own link is known; say so in the UI.
- Each link shows: people who opened it, people who received the files, downloads. Real rows only.
- The link travels through the whole path (join check, password, payment, "send again"), so a person who had to join first is still counted for the link they came from, and a revoked link cannot be used halfway through.
- The limit of people is enforced atomically (concurrent test). Someone already counted is not counted again.
- An off, expired or full link gets its own honest text and never reveals the code's name.
- Links are found only after codes, folders and guardian tickets: no existing payload may change meaning. A new code may not take a link's payload.

## Lanes
- L: F1 + F4. I: F2 + F3. Same working tree, different files. New files per feature; keep edits to shared files (bot.go, menu_code_page.go, web.go, i18n, registry) small and re-read before each edit.
- A third agent (`texts-small`) is moving shared code of `internal/botcopy` and `products/webkit/src/bottext` into kit. Do not edit existing files there until it is done; add texts in a new file of `internal/botcopy`.
