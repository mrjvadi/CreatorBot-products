# Lane A: code authoring (bot and panel)

Everything an admin does to build a code now exists in both the bot and the
panel. Features: P-01..P-08, P-14, P-15, P-17, P-32, P-35, G-1..G-4, G-6..G-9.
No migration (the 0005 columns were enough); one settings key, `code_prefix`.

## Bot commands (all `manage_codes`, except `/codestats` = `view_stats`)

A permission failure answers "unknown command", like every other command.
Positions are numbered from 1.

| Command | What it does |
|---|---|
| `/newcode` | random code (prefix + 8 characters), titled with itself, then waiting for files |
| `/newcode - <title>` | random code with a title |
| `/newcode <code> [title]` | as before; a lone code titles itself |
| `/title <code> <title>` | change the title (1..200 characters) |
| `/caption <code> <n> [text]` | set item n's caption; no text clears it. Drops the old formatting. |
| `/rm <code> <n>` | remove item n, the rest move up |
| `/move <code> <from> <to>` | move one item |
| `/rename <code> <new>` | change the code itself (old links stop working) |
| `/link <code>` | the `t.me/<bot>?start=<code>` deep link |
| `/codes [text] [page]` | list 10 per page, newest first; text searches slug and title |
| `/sendme <code>` | the code as delivered to the admin, no gates, not counted |
| `/codestats <code>` | real counts: total, unique people, 24h/7d/30d, last receive, last 7 days |
| `/prefix [text\|off]` | the prefix of random codes |

`/newcode` and the `/attach` flow reply with the deep link when the bot's
username is known (`bot.Config.BotUsername`).

Albums: files sent as one album get one reply that is edited with the running
count (`attach_album.go`), instead of one reply per file.

Adding a file uses `AddItem`, which locks the code row, so files arriving
together never collide and a panel reorder cannot undo a file just added.

## API routes

| Route | Permission | Notes |
|---|---|---|
| `POST /api/codes` | manage_codes | `{slug?, title?, attach?}`; no slug = random with the prefix; 409 if taken; `attach` also starts the attach flow |
| `GET /api/codes?q=&after=&limit=` | any admin | **response is now `{items, next, total}`** when the store pages (it always does in production); keyset cursor; search in slug and title |
| `PUT /api/codes/{slug}/slug` | manage_codes | rename |
| `POST /api/codes/{slug}/items/attach-request` | manage_codes | puts the calling admin in the bot's attach state and messages them; `{waiting, notified, available}` |
| `DELETE /api/codes/{slug}/items/attach-request` | manage_codes | stop waiting |
| `GET /api/codes/{slug}/attach-status` | manage_codes | `{waiting, available, items, updated_at}`, polled while waiting |
| `PUT /api/codes/{slug}/items/order` | manage_codes | `{order: [current positions in the new order]}`; anything but a permutation is 400 |
| `PUT /api/codes/{slug}/items/{pos}` | manage_codes | `{caption}` (max 1024) |
| `DELETE /api/codes/{slug}/items/{pos}` | manage_codes | |
| `POST /api/codes/{slug}/send-me` | manage_codes | to the calling admin only; skips items of an old token; 409 if the admin never started the bot |
| `GET /api/codes/{slug}/stats?days=` | view_stats | per-code numbers + daily series + the code's locks |
| `GET\|PUT /api/settings/code-prefix` | read: any admin, write: manage_codes | |

The attach bridge: the host wires `bot.NewAttachBridge(state)` into
`web.Options.Ext["attach"]`, sharing the bot's conversation state, so the panel
"add files" and the bot's `/attach` are the same state.

## Panel

`pages/codes/`: `Codes.tsx` (list), `NewCode.tsx` (`/codes/new`, perm `codes`),
`Code.tsx` (editor; renders the `cards`, `actions` and `after` slots),
`Items.tsx` (files card), `LinkCard.tsx`, `CodeStats.tsx`, `codes.css`;
`api/codes.ts`; `i18n/codes.ts`.

Pages and states to review:

- **Codes list:** loading skeleton; error with retry; empty (no codes, with a Create button); empty search; list (table at 1440, cards at 390); "Show more" with loading and error; result count ("N codes" / "N codes match"); search is debounced 300 ms and server-side.
- **New code:** form (code, title, "send the files right after"), inline validation of the code, error notice (409 taken), busy; the random-code prefix card with its own save.
- **Code, link card:** deep link with Copy (copied state, clipboard-blocked fallback), Open in Telegram, Send me (sending state), Change the code (prompt); no-bot-name variant; view-only admin sees the link and Copy only.
- **Code, files card:** empty; list with up/down/edit/remove (44 px targets, the up/down buttons are the keyboard alternative to dragging); caption editor with counter and limit; remove confirm; old-token rows; the attach box in three states (idle, waiting with a pulse and a live count, bot-could-not-message-you warning) plus "not available" when no bridge is wired; view-only variant.
- **Code, statistics:** loading, error, zero received, numbers plus a daily bar chart, channel-lock numbers. Only shown with `view_stats`.

The editor no longer discards typed-but-unsaved form values when the files
change (it resets only when the code's own fields change).

## Tests

- store (real Postgres, RLS): AddItem (incl. 10 concurrent adds), RemoveItem, ReorderItems (keeps file ids, fingerprints, covers, storage, entities), refusal of non-permutations, MoveItem, SetItemCaption, RenameCode, NextFreeSlug (collision and exhaustion), CodesPage (walk, ties, search, LIKE characters, cursor), DeliveriesForCode, cross-instance refusal of every edit.
- bot: `/newcode` variants, edits, `/codes` paging and search, `/sendme` not counted, `/codestats`, `/prefix`, the permission matrix, album collapse, and the pending-state race (attach requested through the bridge, file arrives in the bot).
- web (fake store): each route, the permission matrix (manage_codes vs view_stats vs none), bad input leaves the code unchanged, the old array shape for a store without paging.

## Known limits

- `PUT /api/codes/{slug}` and the bot's gate commands still save through `SaveCode`, which rewrites the items from what they loaded. A file added in the few milliseconds between that load and save would be lost. A settings-only save (the same upsert without touching items) removes it; not done here because it edits shared code paths.
- The web send-me sends each item plainly with `SendFile`; the bot's `/sendme` runs the delivery pipeline's send stage, so it picks up Lane B's rendering. The web route should call the same renderer once B lands.
- Per-lock numbers are per channel across all codes (a membership belongs to the channel, not to one code), and are labelled so.
- Editing a caption drops its formatting (entities describe the old text).
- Code-level caption override (P-07 second half) is not built; Lane B renders.
- `/move` is taken by this lane (reorder items). Lane F's "move to folder" needs another name.
