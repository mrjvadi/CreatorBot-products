# Lane B: delivery rendering

Migration `0007_delivery.sql`, DB prefix `upl_b_`. Rows: P-07 (render side), P-09, P-12, P-20, P-33, P-36, P-39..P-44, P-90.

## What was built

- **Albums.** `code.Render` (pure, `internal/code/render.go`) plans a delivery: consecutive items of a compatible class share an album of at most 10 (photo+video mix; documents only with documents; audio only with audio); voice, sticker, video note and animation are always sent alone; a run of one is a single message. Order is never rearranged. sendMediaGroup has no reply_markup (BOTAPI_FACTS), so any buttons are for a later follow-up message (Lane D).
- **Caption entities.** Captured at upload by the `entities` attach step (order 10) from the admin's `caption_entities` and sent back as `caption_entities` (never with parse_mode). Plain captions stay plain.
- **protect_content** on every request of a code (singles, albums, trailer). Command, panel, and the instance default for new codes.
- **Video cover.** Stored with its own token fingerprint; sent only on `video` and only when it belongs to the running token. Set by `/cover` (photo conversation) or from the panel, which asks the admin to send the photo to the bot (the panel cannot upload).
- **show_caption_above_media** only on photo / video / animation (albums: photo / video). Refused by the bot and the API for other kinds.
- **Signature** `{code} {count} {downloads}` appended to the last caption; if the last item cannot carry a caption (sticker, video note) or the caption would exceed 1024 UTF-16 units, it goes out as a follow-up text so it is never lost. `{downloads}` counts this delivery.
- **Delivery defaults** (new codes only): forward lock and auto-delete seconds, applied by `store.ApplyNewCodeDefaults`.
- **Strip links** at upload (URLs, t.me, @mentions; `text_link` keeps its words), entities re-aligned in UTF-16.
- **Auto-delete notice:** custom text (`{time} {sec} {min}`, plain text), off, keep. Replaces the core notice via `Delivery.WarnDone`.
- **Preview chats** (`preview_chats` table, max 20) and preview send (no signature).
- **Global per-code cap**, race-safe: `store.ReserveDelivery` locks the code row `FOR UPDATE`, counts, inserts the delivery row; failed sends release it. Fails closed if the store cannot enforce it.

## Bot commands

| command | permission |
|---|---|
| `/protect <code> on\|off`, `/cap <code> <n>`, `/capabove <code> <n\|all> on\|off`, `/cover <code> [n\|all] [off]`, `/delivery <code>` | manage_codes |
| `/signature [on\|off\|clear\|<text>]`, `/removelinks on\|off`, `/defaults [protect on\|off \| autodel <seconds>]`, `/warn [on\|off \| keep on\|off \| text <t>\|reset \| text reset]` | manage_settings |
| `/preview ls`, `/preview send <code>` | manage_codes |
| `/preview add <chat_id> [title]`, `/preview rm <chat_id>` | manage_settings |

Without the permission every one answers "unknown command".

## API routes

`GET|PUT /api/codes/{slug}/delivery` (PUT: manage_codes), `POST /api/codes/{slug}/delivery/cover` (manage_codes; needs `Ext["delivery.cover_request"]`), `POST /api/codes/{slug}/preview` (manage_codes), `GET|PUT /api/settings/delivery` (manage_settings), `GET /api/previews` (codes or settings), `POST /api/previews`, `DELETE /api/previews/{chat}` (manage_settings).

## Panel

- Code page: "Delivery" card via `pages/codes/slots/delivery.tsx`. States: loading, error, empty (no files), normal, cap full, waiting-for-cover notice, no preview chat hint, preview results (sent / failed per chat), view-only.
- `/delivery` page (`pages/delivery/`, nav "Delivery", perm settings): signature, defaults, auto-delete notice, preview chats (list, add, confirm-remove, empty, error). A link card in Settings via `pages/settings/slots/delivery.tsx`.

## Shared files edited (minimal)

- `internal/bot/deliver.go`: `Delivery.ReservedID`, `Delivery.WarnDone`; `stepWarn` honours WarnDone; `stepRecord` completes a reserved row; `deliver()` releases a reservation when nothing was sent.
- `internal/bot/admin.go`: one line in `cmdNewCode` calling `applyNewCodeDefaults`.
- `cmd/uploaderd/main.go`: shared `botState` variable and one `Ext` entry (`web.ExtCoverRequest`).

## Integration notes

- **Lane A's create-code routes must call `store.ApplyNewCodeDefaults(ctx, c)` before `SaveCode`** (via `storeAs`) so panel-created codes get the defaults.
- `web.CoverRequester` must be a named-type conversion in Ext (a bare func would not type-assert).
- Lane G's `ItemFallback` is honoured per item, including after an album fails.
- SDK: nothing missing; `SendFileOpts`, `SendMessageOpts`, `SendMediaGroupExt` were enough.

## Tests

`internal/code/render_test.go` (golden album splits, signature, entities, clamp, defaults, validation, StripLinks), `internal/sendplan` (real tg.Client against a fake HTTP API: protect, cover, entities, caption-above, fallback, 403/429), `internal/store/delivery_test.go` (settings, previews, cap under 40 racers, last place of two, release, per-instance), `internal/bot/delivery_render_test.go` (end to end incl. 12 concurrent redeemers under cap 3, permissions), `internal/web/delivery_test.go` (routes and permission matrix), `migrations/isolation_test.d/0007_delivery.sql`.

## Known limits

- Caption editing and HTML to entities (D-13) belong to Lane A; Lane B only renders stored entities.
- Warn text is plain text (no markup). Cover needs the bot conversation (no panel upload).
- `show_caption_above_media` is not captured from the admin's upload message (the SDK Message lacks it); set it with `/capabove` or the panel.
- Albums are always used when 2+ compatible consecutive items exist (no per-code switch).

### Code delivery auto-delete

Code delivery uses whole seconds in the bot, panel, and API. Use
`/autodel <code> <seconds>`, `/defaults autodel <seconds>`, or
`/bulk autodel <seconds>|off`. Zero turns it off. A delay can be at most
172,800 seconds, subject to Telegram's [message deletion window](https://core.telegram.org/bots/api#deletemessage).
The delivery worker sweeps every 10 seconds.

New codes inherit 30 seconds when the instance has never set a default.
An explicit legacy default, including zero, is still honored. Existing code
delays are stored in seconds and need no data migration. Broadcast timers
have a separate API.

| API | Seconds field | Legacy field still accepted |
| --- | --- | --- |
| `GET/PUT /api/codes/{slug}` | `auto_delete_seconds` | `auto_delete_minutes` |
| `GET/PUT /api/settings/delivery` | `default_autodelete_seconds` | `default_autodelete_min` |
| `POST /api/tools/autodelete` | `seconds` | `minutes` |

Seconds take precedence, including an explicit zero. The code and delivery
settings views retain a legacy minute projection rounded up. Echoing that
projection back to the current API preserves the exact delay.

Backups still use format 2 with exact code delays, and restore accepts format 1
minute values. Settings saves store exact seconds alongside rounded-up legacy
minutes, so an older binary can still read a saved default. An edit by the old
binary takes precedence when upgrading again. A legacy-only overwrite restore
replaces the full default, and skip preserves an existing default as a pair.
An older binary can still enforce existing code delays from the database, but
its minute-based editors cannot round-trip sub-minute precision. On rollback,
an instance that never saved a default reverts to the older binary's implicit
default until upgraded again.

در ابزارهای گروهی، مقدار اولیهٔ «حذف خودکار» ۳۰ ثانیه است. ورودی اعداد فارسی و عربی را به مقدار عددی تبدیل می‌کند. خالی‌کردن ورودی عملیات را غیرفعال می‌کند و صفرِ صریح حذف را خاموش می‌کند. پنل در برنامهٔ آپلودر embed می‌شود و برای انتشار تغییر واحد و WebSocket باید خود ایمیج آپلودر به‌روز شود.
