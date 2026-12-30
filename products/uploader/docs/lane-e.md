# Lane E: Broadcast v2

Migration `0010_broadcast_v2.sql`. Rows closed in PARITY.md section 1: P-130 (fix), P-131, P-132, P-133, P-134, P-136, P-139, G-14. P-137 (configurable pace) was not built: the pace stays fixed at 20 sends a second.

## What was built

A broadcast has a **kind**:

| Kind | Sent with | Source |
|---|---|---|
| `text` | `sendMessage` (plain; HTML only if asked) | typed text |
| `copy` | `copyMessage` (no "forwarded from") | a message the admin sends to the bot |
| `forward` | `forwardMessage` | same |
| `code` | the code's items, one message each | a code of this instance |

Common options: `pin` (pin the first message in each chat), auto-delete minutes (0 to 2880), a URL button (text and copy only; `forwardMessage` has no markup).

### Behaviour worth knowing

- **Cursor per user.** The run moves the cursor after every user, not every batch of 100. A restart resumes at the next person; the worst case is one duplicate for the user that was being sent when the process died. Every kind resumes the same way.
- **429.** One wrapper (`bcSender.call`) per request: sleep `retry_after` plus a second, tell the status page, write `limited_until` on the row (the panel shows it), then repeat the same request (up to 4 tries). For a code broadcast this is per item, so a limit in the middle of a code never skips an item.
- **Source gone.** `message to copy/forward not found` (and a dead file id on the first item of a code) ends the broadcast as `failed` with a reason, once, instead of failing for every user.
- **Pin.** Non-fatal. A failed pin is logged and the send still counts.
- **Text** goes through `SendMessageOpts` with no parse mode, so a plain `<` or `&` arrives as typed (the 400 of the old HTML parse mode is gone). `parse_html` opts into HTML. A Telegram client without options falls back to `SendMessage` with the text escaped.
- **Code broadcast refuses gated codes.** `Code.BroadcastBlocker` returns disabled, expired, empty, password, locks, entitlement or stale. A broadcast delivers files without asking the gate, so a code with a password, join lock or subscription would leak (UP-04). It is refused up front in the bot and the API, and checked again when the run starts. A broadcast is not a download: no delivery row, no per-user count.
- **Delete now.** Every sent message is recorded (one row per message; before, only auto-delete broadcasts recorded anything). `RequestBroadcastDelete` stops a running broadcast, stamps `delete_requested_at` and makes every undeleted message due; messages recorded after that moment are due immediately. The sweep deletes in paced batches; a 429 on a delete leaves the message unmarked and waits. Telegram only deletes messages younger than 48 hours; older ones are counted as processed but remain (the panel and the bot say so).
- **Deleting a code** cancels its open broadcasts (database trigger), so a code broadcast never points at nothing.

### Draft flow (copy and forward)

A copy/forward needs a Telegram message, so it starts as a **draft** row (`awaiting`). The admin sends the message to the bot; a message hook (`broadcast-draft`, order 40) takes the next non-command message of an admin who has an awaiting draft younger than 10 minutes, stores `(chat, message_id)` and a preview, and moves it to `ready`. Nothing goes out until the admin confirms (a button in the bot, or in the panel). One open draft per admin: a new one cancels the old. A stranger, or an admin with no draft, is never captured: their message goes on as usual (an admin typing a code still gets the code).

This is the same shape as the attach flow but the state is a database row, not Redis chat state, so the panel can open a draft and the bot can complete it, and a restart loses nothing. (Deviation from the plan, which said "pending kind".)

## Bot

`/bc` (permission `broadcast`; others see "unknown command"), `/broadcast <text>` unchanged.

```
/bc copy    [pin] [del=N] [btn=Title|https://...]   then send the message
/bc forward [pin] [del=N]                           then send the message
/bc code <code> [pin] [del=N]
/bc text [pin] [html] [del=N] [btn=Title|url] <text>
/bc status [id]   /bc list   /bc stop <id>   /bc del <id>   /bc cancel
```

Callbacks `bc:go|no|stop|del|delyes|back:<id>`. After confirming, the confirmation message becomes the **live status**: the loop edits it every few seconds (progress, blocked, failed, waiting for Telegram, final state) with Stop while it runs and "delete from users' chats" afterwards (with a confirm step). In `btn=`, underscores in the title are spaces.

## API (`internal/web/broadcast.go`, `broadcast2.go`)

| Route | |
|---|---|
| `GET /api/broadcasts` | list; each item has kind, pin, parse_html, code_slug, limited_until, last_error, messages, deleted, delete_requested_at |
| `POST /api/broadcasts` | `{kind: "text"\|"code", text, parse_html, code, button_title, button_url, auto_delete_minutes, pin}`; 409 when the code is gated; copy/forward are 400 (use a draft) |
| `POST /api/broadcasts/draft` | `{kind: "copy"\|"forward", pin, auto_delete_minutes, button_*}` creates an `awaiting` draft |
| `GET /api/broadcasts/{id}` | one, for live polling |
| `POST /api/broadcasts/{id}/confirm` | `ready` -> `queued` (409 otherwise) |
| `POST /api/broadcasts/{id}/cancel` | existing; now also cancels drafts |
| `POST /api/broadcasts/{id}/delete-messages` | delete now |
| `GET /api/broadcasts/codes?q=` | the picker: slug, title, items, blocker |

All writes need `broadcast`; reads follow the existing page. The picker searches the newest 200 codes by slug/title, and a code older than that is reachable by typing its exact slug.

## Panel (`pages/broadcast/*`)

One page, `#/broadcast`. States:

- **Composer**: kind selector (radiogroup of four), per-kind body (text + HTML switch; copy/forward explanation; code picker), button fields (text, copy), pin switch, auto-delete minutes, submit. Invalid: the button is disabled with the reason beside it. Text and code ask for confirmation; copy/forward open the draft.
- **Draft card** (above the composer, accent border): *awaiting* (pulsing dot, instruction, "Open the bot" link, expiry time, Cancel draft) and *ready* (the received message preview, Send to everyone with a confirm, Cancel draft). It updates itself every 2 s.
- **History**: loading skeleton, error notice, empty state, and per broadcast a card with kind/status pills, preview, pin/auto-delete/button pills, progress bar with numbers, the Telegram-limit notice, the failure notice, the deletion bar, Stop and "Delete from chats" (both behind a confirm). The list refreshes in place every 2 s while anything is live (the old page blinked to a skeleton on every refresh).
- Read-only admins see the history and a notice, no composer.
- Codes in the picker that cannot be broadcast are disabled with the reason; empty/no-match/error states exist.
- Strings in `i18n/broadcast.ts`; API in `api/broadcast.ts`; styles in `pages/broadcast/broadcast.css` (tokens from `styles.css` only). Phone: kinds in a 2x2 grid, 44 px targets, card actions full width.

## Tests

- `internal/bot/broadcast_v2_test.go` (real store): text plain/HTML, copy flow end to end (draft, capture, confirm, copy, pin, live status edit, delete-now sweep), draft capture only for the right admin, forward, code delivery + gated refusals, code deleted while queued, **resume mid-run for each of the four kinds**, cursor after every user (interrupted mid-run), **429 honoured for each kind** (the request is repeated, not skipped), **copy/forward of a deleted source fails once not per user**, pin failure non-fatal, delete-now stops a running broadcast and catches late messages, 429 on delete, auto-delete timer, bot button option.
- `internal/store/broadcasts_test.go`: kind validation, draft ownership/replacement/TTL path, failed broadcasts, late messages after delete-now.
- `internal/web/broadcast2_test.go`: routes, permissions, gated code, draft, confirm, delete-now, picker.
- `migrations/isolation_test.d/0010_broadcast_v2.sql`: kind CHECKs, FK to codes (per instance), trigger on code deletion, RLS on both tables.

## Known limits

- A copy/forward of an **album** sends only the one message the admin sent.
- The 10-minute draft window is checked when the message arrives; an expired draft stays in the history as "Stopped".
- Delete-now cannot remove messages older than 48 hours (Telegram).
- A crash while sending to one user can send that user one duplicate.
- Code broadcasts send items with `SendFile` (entities and protect_content only if the Telegram client supports options); album grouping, covers and storage fallback belong to Lanes B and G.
- `internal/web/dist` is rebuilt by `npm run build`.
- Existing flake, not from this lane: `TestLockStatsCountWhoCameAndWhoStayed` counts `memberships` rows that earlier runs leave (the test reset does not clear that table), so it passes on a fresh database and fails when the suite is run a second time on the same one.
