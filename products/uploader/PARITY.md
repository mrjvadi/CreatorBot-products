# uploader: feature parity with the old uploader-bot, and the plan to close it

Audit date 2026-11-01. Old bot = `uploader-bot` at `60863c1~1` in CreatorBotV3 (read with `git show`, nothing checked out).
New = this directory. Status is based on reading the new code (`internal/bot`, `internal/store`, `internal/web`, `web/src`, `migrations/0001-0004`), not on the README.

Vocabulary. BOT column: `have` / `partial` / `missing` / `oos` (out of scope by rule). PANEL column: `have` / `partial` / `missing` / `n/a`. `unverified` means I could not confirm it from code or docs.
Lane column refers to section 4.

**Status 2026-11-06:** lanes 0, A, B, C, D, E, F, P and G are built and merged into this tree; Lane H (user uploads with an admin approval queue) is built on the backend and the HTTP API (docs/lane-h.md, migration 0012, uncommitted); its panel page is the one step left. P-93 (auto-approve) is deliberately not built.

**Status 2026-11-01:** Lane 0 (seams) is DONE (section 4.0). Owner decisions are recorded in section 3 as DECIDED. D-01 was revised: the uploader may sell paid access to its own end users with the renter's own gateway keys (new Lane P, replacing Lane X). Bot API facts are verified in `BOTAPI_FACTS.md` (Bot API 10.3).

Ground facts about the new code that drive many rows (all verified):

- Bot delivery (`bot.deliver`) sends each item with `tg.SendFile(chat, kind, file_id, caption)`: plain-text caption, no `parse_mode`, no `caption_entities`, no `protect_content`, no reply markup, no album. `SendMediaGroup` exists in the SDK but nothing calls it.
- `code_items.caption` is `m.Caption` (plain). Entities are dropped at upload (`bot.attach`), so bold/links/spoilers in captions are lost.
- The bot has no inline admin menu. Admin = text commands (`/newcode /attach /done /lock /unlock /setlock /password /limit /expire /autodel /enable /disable /delete /info /welcome /offer /slots /admin /admins /panel /broadcast /stats /ban /unban /msg /pause /resume`).
- Users have no menu, no browse lists, no text search. A user's text is treated as a code. Inline search exists (ungated codes only, title/slug).
- `folders` table and `codes.folder_id` exist, but the store has no folder functions at all, and neither the bot nor the API exposes folders.
- `codes.entitlement` exists and is displayed read-only, but nothing can set it (no command, no API field) and `bot.collect` never sets `gate.Evidence.Entitled`. A code with an entitlement would be refused for everybody.
- Panel API for codes: `GET /api/codes` (limit 200), `GET|PUT|DELETE /api/codes/{slug}`. PUT edits only title/enabled/limit/auto-delete/expiry/locks/password. There is no create, no item editing, no folder.
- Backup is export-only (`GET /api/backup`), reads `Codes(ctx, 500)` so a bot with more than 500 codes gets a silently truncated backup. There is no restore anywhere. **Closed by Lane G:** one streamed format for the bot and the panel, with restore (preview first) on both.
- `getUpdates` is called with `allowed_updates = [message, callback_query, inline_query]` only. `my_chat_member`, `chat_member`, `message_reaction` are never requested.

---

## 1. Feature matrix

Old source abbreviations: h=tgbot/handlers.go, bot=tgbot/bot.go, cb=tgbot/callbacks.go, am=tgbot/admin_menu.go, ap=tgbot/admin_panel.go, ax=tgbot/admin_extra.go, me=tgbot/media_edit.go, mo=tgbot/media_order.go, ms=tgbot/media_slideshow.go, mc=tgbot/media_cover.go, hp=tgbot/helpers.go, lp=tgbot/locks_panel.go, ll=tgbot/locks_leave.go, um=tgbot/user_menu.go, uu=tgbot/user_uploads.go, bc=tgbot/broadcast.go, bf=tgbot/backup_file.go, bk=tgbot/bulk.go, dg=tgbot/delivery_gate.go, da=tgbot/delivery_ads.go, mf=tgbot/misc_features.go, rx=tgbot/reactions.go, po=tgbot/pay_online.go, fu=tgbot/folders_ui.go, nq=tgbot/nats_query.go, nc=tgbot/nats_config.go, mcm=tgbot/mychatmember.go, st=store/*, mod=models/*.

### 1.1 Authoring: codes and items

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-01 | Upload files to make a code (all 8 kinds: photo, video, audio, document, animation, voice, video_note, sticker) | ap finishUpload, h adminHandleMedia | have | have | A | `/newcode` + send + `/done`. `tg.Extract` covers all 8. Panel cannot create a code at all (no POST). **Lane A built (see docs/lane-a.md).** |
| P-02 | Multi-file / album code (several files in one code) | ap, bot AlbumAdd | have | have | A | Works via repeated attach. Bot replies once per album member (old suppressed replies inside a media group): UX spam. **Lane A built (see docs/lane-a.md).** |
| P-03 | Auto-generated random code with per-bot prefix (`ux_Ab3xK9pQ`) | st GenerateUniqueCode, EnsureCodePrefix | have | have | A | New requires the admin to type the slug. Random slug generation and an optional prefix are absent. **Lane A built (see docs/lane-a.md).** |
| P-04 | Add more files to an existing code | (old: only via re-upload; store AddFileToCode had no UI) | have | have | A | `/attach <code>`. Not an old feature; listed because the panel lacks it. **Lane A built (see docs/lane-a.md).** |
| P-05 | Remove one file from a code | (old: store method, no UI) | have | have | A | New gap, not parity. **Lane A built (see docs/lane-a.md).** |
| P-06 | Reorder files in a code (up/down) | mo adminFilesOrder/adminFileMove | have | have | A | Item `position` exists and `SaveCode` rewrites items atomically, so this is cheap. **Lane A built (see docs/lane-a.md).** |
| P-07 | Edit code caption (override) | h adminSaveCaption, cb code_edit_caption | partial | partial | A, B | New has only per-item caption fixed at upload. No edit anywhere. **Lane A built (see docs/lane-a.md).** Per-item caption edit only; a code-level caption override and the rendering are Lane B. Lane B: rendering side built (docs/lane-b.md). |
| P-08 | Edit code title | (old had no title; caption served) | have | have | A | Panel PUT edits title; bot has no `/title`. **Lane A built (see docs/lane-a.md).** |
| P-09 | Caption keeps formatting (entities: bold, links, spoiler) | hp sendMedia, util EntitiesToHTML | have | partial | B | New drops entities at upload and sends plain. Data-loss regression vs old. **Lane B (docs/lane-b.md): built.** |
| P-10 | Delete code | h adminDeleteCode, cb | have | have | - | `/delete`, panel dialog. |
| P-11 | Enable / disable code | (old had is_active on locks only; code Pending) | have | have | - | New feature. |
| P-12 | Code types once / limited (global max_use) / unlimited / expiry | mod CodeType, bot userDeliverCode | have | have | B | Old only enforced `limited` and `expires_at`; no UI ever set `max_use` or `type`. New has per-user cap + expiry, no global cap. Global cap is a decision (D-12). **Lane B (docs/lane-b.md): built.** |
| P-13 | Expiry time on a code | mod ExpiresAt (no UI in old) | have | have | - | `/expire <hours>`, panel datetime. Better than old. |
| P-14 | Per-code deep link (`t.me/bot?start=code`) shown to admin | ap deepLink | have | have | A | `/start <code>` works. Neither `/newcode` reply nor the panel shows the link. **Lane A built (see docs/lane-a.md).** |
| P-15 | Admin "send me this code" (preview as user) | ms code_resend | have | have | A | Admin can just type the code in the bot; no panel button. **Lane A built (see docs/lane-a.md).** |
| P-16 | Slideshow browse of codes in Telegram | ms adminSlideshow | oos | n/a | - | Replaced by the web list. Not planned. |
| P-17 | List codes (admin) | h adminListCodes | have | have | A | Bot has no `/codes` list command. Panel lists only 200 newest, client-side search; older codes are unreachable. **Lane A built (see docs/lane-a.md).** |
| P-18 | Search codes by code, caption or media type ("video") for users | st SearchCodes, mediaTypeKeyword | have | n/a | D | New: inline only, title/slug, no caption/type search, no text-message search. **Lane D built (docs/lane-d.md).** |

### 1.2 Per-code edit menu (every button of `kbCodeAdvanced`)

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-20 | Forward lock toggle (`protect_content`) | me code_toggle_forward, hp sendMedia | have | have | B | Bot API `protect_content`. No column, no send option. **Lane B (docs/lane-b.md): built.** |
| P-21 | Anti-filter / auto-delete per code | me code_toggle_antidl | have | have | - | `/autodel <code> <seconds>` (max 48h), durable via `deliveries`. New codes default to 30s unless explicitly configured. |
| P-22 | Per-code "channel lock" toggle | me code_toggle_channel | have | have | C | Old toggle was effectively ignored (global locks always applied). New has a per-code list of chats instead. See P-40..P-52. Built in Lane C (docs/lane-c.md).|
| P-23 | Per-code "subscription required" toggle | me code_toggle_sub | have | have | P | Bot sells paid access (D-01 revised). Per-code gate fed by the bot's own subscription tables via an evidence provider. |
| P-24 | Force "seen" gate (fake: click a button to unlock) | dg sendGate | missing | missing | - | Fake. Recommend drop (D-02). |
| P-25 | Force "react" gate (fake: 3 emoji buttons) | dg sendGate | missing | missing | - | Fake. Recommend drop (D-02). |
| P-26 | Fake likes count | me code_set_likes | missing | missing | - | Fake counter. Recommend drop (D-02). |
| P-27 | Fake downloads count | me code_set_downloads | missing | missing | - | Fake. Old also never displayed it (only likes and views). Drop. |
| P-28 | Fake views count (appended to last caption) | me code_set_views, bot sendFiles | missing | missing | - | Fake. Drop; show real count instead (D-02). |
| P-29 | Per-user download limit | me code_set_limit | have | have | - | `/limit`, panel. |
| P-30 | Password set/remove | me code_set_password | have | have | - | argon2id, write-only in API. Old stored plaintext. |
| P-31 | Password brute-force lockout | h userCheckPassword | have | n/a | - | Improved (DB-atomic, UP-03). |
| P-32 | Edit caption | me code_edit_caption | have | have | A | See P-07. **Lane A built (see docs/lane-a.md).** |
| P-33 | Video cover | mc adminSaveCover, me | have | have | B | Bot API `cover` on sendVideo (8.3). Old passed a photo file_id as `Thumbnail`, which Bot API does not accept as file_id: very likely never worked (unverified). **Lane B (docs/lane-b.md): built.** |
| P-34 | Move code to folder | me code_move, fu adminCodeMoveTo | have | have | F | |
| P-35 | Reorder files | me code_order | have | have | A | See P-06. **Lane A built (see docs/lane-a.md).** |
| P-36 | Send preview to preview channels | me code_send_preview, ax | have | have | B | Needs a preview-channel registry (P-90). **Lane B (docs/lane-b.md): built.** |
| P-37 | Delete from edit menu | me | have | have | - | |
| P-38 | Info of a code (counts, gates) | h adminEditCodeMenu | have | have | - | `/info`, panel detail. Bot `/info` prints Title unescaped in HTML (bug, minor). |

### 1.3 Delivery rendering

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-39 | Deliver multi-file code as one Telegram album | bot sendFiles (SendAlbum) | have | n/a | B | New sends items one by one. `sendMediaGroup` takes 2-10 items; photo+video mix OK, documents/audio only with their own kind; voice, sticker, video_note, animation cannot be grouped. Old had `albumCompatible`. **Lane B (docs/lane-b.md): built.** |
| P-40 | Signature appended to last caption, placeholders `{code} {count} {downloads}` | bot sendFiles, am | have | have | B | Setting `signature` + toggle. **Lane B (docs/lane-b.md): built.** |
| P-41 | Strip links from captions on upload | ap maybeStripLinks | have | have | B | Low value; setting. **Lane B (docs/lane-b.md): built.** |
| P-42 | Default forward-lock for new codes | ap applyUploadDefaults | have | have | B |  **Lane B (docs/lane-b.md): built.** |
| P-43 | Default auto-delete (anti-filter) for new codes | ap applyUploadDefaults, am antidel page | have | have | B |  **Lane B (docs/lane-b.md): built.** |
| P-44 | Auto-delete warning message | bot userDeliverCode | have | have | B | New sends a fixed text. Old: custom text with `{sec}`, off switch, "keep warning" switch. **Lane B (docs/lane-b.md): built.** |
| P-45 | Resend button under the file | hp resendRow, cb code_resend | have | have | D | Needs a callback + redeem without re-gating? Must re-run the gate. **Lane D built (docs/lane-d.md).** |
| P-46 | Real like / dislike buttons with counts under the file | rx reactToggle, st reaction | have | have | D | Table `code_votes`. Distinct from the fake counter. Decision D-03. **Lane D built (docs/lane-d.md).** |
| P-47 | Report button -> notifies all admins with delete/ban actions | h notifyAdminsReport | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-48 | "Comment" button | am (setting only) | missing | missing | - | Old toggle `show_comment` existed in the settings page but no handler exists anywhere. Not a real feature. |
| P-49 | Ad injected after delivery (title, text, URL button; random pick) | da sendActiveAd, mod Ad | partial | partial | D | Decision D-04. **Lane D built (docs/lane-d.md).** footer URL buttons = start buttons only. |
| P-50 | Delivery of a file whose `file_id` died -> fallback copy from storage channel | hp sendFromStorage | have | n/a | G | **Lane G built (docs/lane-g.md).** `deliver_storage.go`: the copy is used on a dead `file_id` or another token's item, never on 403/429. Nothing for the panel to do at delivery time; it shows the channel's counts and stops calling a copied item stale. |
| P-51 | Throttle between repeated requests (`spam_delay`) | mf spamOK | have | have | D | Redis `SET NX EX`. **Lane D built (docs/lane-d.md).** |
| P-52 | Blocked / bot-off / pending / expired / limit messages | bot userDeliverCode | have | n/a | - | Fixed texts; customization in P-80. |

### 1.4 Locks (join gates)

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-60 | Lock kind: channel | mod LockChannel, lp | have | have | - | Chat id; the renter's bot must be admin there. |
| P-61 | Lock kind: group | mod LockGroup, lp | have | have | C | Same mechanics (chat id). Only numeric id accepted. Built in Lane C (docs/lane-c.md).|
| P-62 | Add lock by `@username` (resolve) | lp lockSaveAdd | have | have | C | `tg.GetChat` exists in SDK and is unused. Need chat id resolution and an admin-rights check. Built in Lane C (docs/lane-c.md).|
| P-63 | Add lock by forwarding a post | (new idea; `Message.ForwardFromChat` already parsed by SDK) | have | n/a | C | New. Built in Lane C (docs/lane-c.md).|
| P-64 | Lock kind: bot (user must start another bot; held a second bot token) | mod LockBot, lp | oos | n/a | - | Old only displayed it (checkForceJoin skipped bots and links). UP-06 forbids holding the second token. Decision D-05. |
| P-65 | Lock kind: plain link button (not verifiable) | mod LockLink, lp | have | have | C | Optional display button only. Built in Lane C (docs/lane-c.md).|
| P-66 | Mandatory vs optional mode | mod LockMode, lp lockToggleMode | have | have | C | New treats every listed chat as mandatory. Optional locks are shown as extra buttons. Built in Lane C (docs/lane-c.md).|
| P-67 | Global locks (apply to every code) | lp, hp checkForceJoin | have | have | C | Old: all locks were global. New: per-code only (plus platform sponsors). Large behavioural difference: an old renter's whole bot was gated by 1 setting. Built in Lane C (docs/lane-c.md).|
| P-68 | Per-code locks | (new) | have | have | - | `/lock /unlock`, panel. |
| P-69 | Member cap (auto-disable after N joins) | mod MemberCap, ap countLockJoins | have | have | C | `memberships` table already counts real joins; do not use Redis SetNX like old. Built in Lane C (docs/lane-c.md).|
| P-70 | Lock title and join link | lp | have | have | - | `/setlock`, panel. Stored as `lock.<chat>` setting; orphan keys never cleaned. |
| P-71 | Delete lock | lp lockDelete | have | have | C | Unlock from code removes it from that code; the title/link setting stays. No library page. Built in Lane C (docs/lane-c.md).|
| P-72 | "I joined" re-check button | ap onCheckJoin | have | n/a | - | |
| P-73 | Leave report (tell user who left a lock to rejoin) | ll onChatMember | have | have | C | Needs `chat_member` in allowed_updates and bot admin. Old fired on any lock chat. Built in Lane C (docs/lane-c.md).|
| P-74 | Lock performance stats (sent / joined / inside / left) | (new) | have | have | - | `memberships`, UP-13. |
| P-75 | Platform/sponsor slots, offered slots | (new, UP-11) | have | have | - | `sponsor/v1`, `member/v1`. Untouched. |
| P-76 | Report join events to adsbot | mcm, JoinPublisher | have | n/a | - | Replaced by `sponsor/v1` MembershipEvent. |
| P-77 | `check_bot` via member-bot with stored token | mod CheckBot | oos | n/a | - | Replaced by `member/v1`. |

### 1.5 Folders

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-80a | Create folder / subfolder | h stepNewFolder, fu | have | have | F | Table exists (`folders`, slug, title, parent). No store method. |
| P-80b | Delete folder | cb folder_delete | have | have | F | Decide: forbid if non-empty or move children to parent. |
| P-80c | Browse folder tree (admin) | fu adminFolderBrowse | have | have | F | |
| P-80d | Move code to folder | fu | have | have | F | `codes.folder_id` ready. |
| P-80e | User-side folder browsing (`folder_open`) | h userOpenFolder | have | n/a | F | Old had the callback but no visible entry point from the user menu (unverified). Lists must respect gates visibility (UP-04). |
| P-80f | Rename / reorder folder | (old none) | have | have | F | New gap. |

### 1.6 Users and access

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-81 | User registry | st user | have | have | - | ids only (UP-10). |
| P-82 | Search user by id | h adminShowUser | have | have | - | |
| P-83 | Search user by @username | st SearchUser | oos | n/a | - | UP-10 stores no names. Decision D-08. |
| P-84 | Block / unblock (admin ban) | h adminToggleBlock | have | have | - | `/ban /unban`, panel with reason. |
| P-85 | Message a user | (new) | have | have | - | |
| P-86 | Reset one user's downloads | ax adminResetUserDownloads | have | have | D | `deliveries` rows delete per user (all codes or one code). **Lane D built (docs/lane-d.md).** |
| P-87 | Reset everybody's downloads | ax adminResetDownloads | have | have | D | Dangerous; confirmation + audit. **Lane D built (docs/lane-d.md).** |
| P-88 | Change a user's subscription | ax adminSetUserSub | have | have | P | Admin grants/changes a user's subscription in the bot's own tables. |
| P-89 | Bot on/off switch | ap togglebot | have | have | - | `/pause /resume`, status page. |
| P-90 | Preview channels (list/add/remove) | ax adminListPreview | have | have | B | Table `preview_chats`. **Lane B (docs/lane-b.md): built.** |
| P-91 | Pending-approval queue for user uploads | uu | have | built | H | **Lane H built (docs/lane-h.md).** Bot buttons and `GET /api/uploads`, approve/reject/send-me. Rejection is final (file_id cleared). **Panel page `pages/uploads/` built** (queue, reject confirm, foreign-token notice, load more). |
| P-92 | Users can upload files and get a code | bot userUploadMedia | have | built | H | **Lane H built (docs/lane-h.md).** Opt-in (`uploads.on`, default off), daily cap, size cap, upload-only ban, bounded queue. Settings (switch with a warning, limits) and bans are in the panel page `pages/uploads/`. |
| P-93 | Auto-approve user uploads | uu, bot | not built | not built | H | **Not built, by the owner's decision (D-03b).** Every file is approved by an admin. |

### 1.7 User-facing menu and texts

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-100 | Reply-keyboard user menu | um kbUserMenu | have | n/a | D |  **Lane D built (docs/lane-d.md).** |
| P-101 | "Newest" list | um userShowList | have | n/a | D | Ungated codes only (UP-04). **Lane D built (docs/lane-d.md).** |
| P-102 | "Popular" list (old: by fake_views) | um | have | n/a | D | Use real delivery counts. **Lane D built (docs/lane-d.md).** |
| P-103 | "Top" list (old: by used_count) | um | have | n/a | D |  **Lane D built (docs/lane-d.md).** |
| P-104 | Text search button | um, h userSearch | have | n/a | D | Old results included gated codes (a leak the README calls out). **Lane D built (docs/lane-d.md).** |
| P-105 | Upload button for users | um | have | built | H | **Lane H built (docs/lane-h.md).** Menu button `upload`, shown only while `uploads.on` is set; the panel switch lives on `pages/uploads/`. |
| P-106 | Help text | um | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-107 | Support text | um | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-108 | Custom labels for the 7 menu buttons | am labels page | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-109 | Show/hide toggles for those buttons | am display page | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-110 | Start buttons (`label\|url` lines under the welcome) | mf startButtons | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-111 | Welcome text | bot onStart | have | have | - | |
| P-112 | Welcome text for admins (`admin_welcome`) | mod | missing | missing | - | Old key defined but never read. Not a feature. |
| P-113 | Custom text: not-a-member prompt | am texts page | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-114 | Custom text: password prompt | am | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-115 | Custom text: code not found | am | have | have | D | Careful: UP-03 says "no such code" and "wrong password" must stay indistinguishable. **Lane D built (docs/lane-d.md).** |
| P-116 | Custom text: subscription required | am | missing | missing | P | Custom "subscription required" text, uses the Lane D text whitelist. |
| P-117 | Inline search on/off toggle | am inline_search | have | have | D | Old toggle was dead (inline used `show_search`). **Lane D built (docs/lane-d.md).** |
| P-118 | Inline search | bot onInlineQuery | have | n/a | - | Gate-safe (UP-04). Still searches title/slug only. |
| P-119 | `/get_<code>` links in search results | h userSearch | partial | n/a | D | Optional. **Lane D built (docs/lane-d.md).** inline result buttons instead of /get_ links. |
| P-120 | Settings push over NATS (`uploader.settings.<id>`) | nc | oos | n/a | - | Replaced by panel/v1. |
| P-121 | Content CRUD over NATS (`uploader.codes.*`, `folders.*`) | nq | oos | n/a | - | Replaced by the panel API. |

### 1.8 Broadcast

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-130 | Broadcast text | bc | have | have | - | Fixed in Lane E: text is plain unless "HTML" is chosen, so `<` and `&` arrive as typed. |
| P-131 | Broadcast any message type (photo, video, file...) by copy | bc bcSendOne (Copy) | have | have | E | Lane E: `copyMessage` of a message the admin sends to the bot (`/bc copy`, or the panel draft flow). |
| P-132 | Broadcast by forward | bc (Forward) | have | have | E | Lane E: `forwardMessage` (`/bc forward`, panel draft). No button (the API has none). |
| P-133 | Broadcast a code's files | (new idea) | have | have | E | Lane E: `/bc code <code>`, panel picker. Gated codes (password, locks, subscription) are refused so a broadcast cannot bypass the gate. |
| P-134 | URL button on a broadcast | (new) | have | have | E | Lane E: `btn=Title|https://...` in `/bc text|copy`; panel fields. |
| P-135 | Auto-delete broadcast after N hours | bc | have | have | - | Max 48h. |
| P-136 | Pin broadcast message | bc Pin | have | have | E | Lane E: `pin`; failure to pin is logged and never fails the send. |
| P-137 | Configurable pace (ms between sends) | bc | missing | missing | E | New fixed at 50ms. Low value. |
| P-138 | Live progress, stop | bc | have | have | - | |
| P-139 | Delete a broadcast's messages right now | bc bcdelnow | have | have | E | Lane E: `/bc del <id>` and the panel button; every message is recorded now (not only auto-delete ones). Telegram only deletes messages younger than 48h. |
| P-140 | Restart-safe resume | (new) | have | n/a | - | |

### 1.9 Settings, bulk tools, payments

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-150 | Bulk: forward lock on all codes | bk | have | have | D | After P-20. **Lane D built (docs/lane-d.md).** |
| P-151 | Bulk: auto-delete on all codes | bk | have | have | D |  **Lane D built (docs/lane-d.md).** |
| P-152 | Bulk: delete all codes | bk | have | have | D | Typed-confirmation. **Lane D built (docs/lane-d.md).** |
| P-153 | Per-bot settings pages (content, antidel, display, access, labels, texts, bc) | am | partial | partial | D | New panel Settings = welcome + offered slots. **Lane D built (docs/lane-d.md).** texts, menu, features pages; delivery texts are Lane B. |
| P-154 | Admin roles with granular permissions | models Admin, ap | have | have | - | Old 9 perms -> new 6 (upload->codes, locks->codes, backup->settings, plans->oos). Bot `/admin add` cannot grant `users` (panel can). |
| P-155 | Add/remove admin | h | have | have | - | |
| P-156 | Stats | ax adminShowStats | have | have | - | Richer than old. No per-code history. |
| P-157 | Inline-button admin panel inside Telegram | am | building | n/a | UX | **D-07 overturned 2026-11-08:** the inline admin panel is built (docs/bot-ux-spec.md, work packages A/B/C; foundation `internal/bot/ui`). The web panel stays the second surface. |

### 1.10 Backup and storage channel

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-160 | Backup export (JSON: codes, files, settings) | bf adminBackupExport | have | have | G | **Lane G built (docs/lane-g.md).** One format (`uploader-backup/2`) for both sides: `/backup` sends the document, `GET /api/backup` streams it with no code cap (G-10 closed). No gateway keys in the file. |
| P-161 | Restore from backup file | bf adminBackupRestore | have | have | G | **Lane G built.** Transactional, never wipes: policy skip or overwrite per slug, always a dry run first, and the preview states how many items will not be deliverable (UP-05, D-11). The panel previews both policies so each confirm button carries its own numbers. |
| P-162 | Backup metadata history | st backup | oos | have | G | **Lane G built.** `backup_runs` and `restore_runs` are written by both sides; reading them back is the panel's History card. No bot command for it, by D-07 (the panel is the admin surface). |
| P-163 | Storage ("DB") channel: archive each upload; fall back to it when file_id dies | hp archiveToStorage, sendFromStorage | have | have | G | **Lane G built.** Setting `storage.chat`, default off; switched on only after `BotRights` confirms the bot may post (fail closed on both sides). `/storage sync` and the panel's Sync button call the same `internal/storagesync`. |

### 1.11 Payments and subscriptions

Lane P (D-01 revised): the bot sells paid access to its own end users with the renter's own gateway keys. Platform money (wallet, creator) is never involved.

| ID | Feature | Old source | BOT | PANEL | Lane | Notes |
|---|---|---|---|---|---|---|
| P-170 | Sub plans CRUD (name, price, days) | h adminSavePlan | have | have | P | Plans CRUD (name, price, currency, days) in the bot's own `sub_plans`. |
| P-171 | Global "subscription required" + per-code flag | bot | have | have | P | Global and per-code "paid access required". Lane P: per-code `/paywall <code> <plan|any|off>` and "all codes" bulk apply (bot + panel). Codes created later are NOT auto-gated. |
| P-172 | Free-downloads quota before paywall | bot | have | have | P | Free quota is a bot-side count (deliveries) before the paywall. |
| P-173 | Zarinpal gateway (request/verify, merchant secret) | po, payment/zarinpal | have | have | P | Renter's own Zarinpal merchant id, encrypted (AES-GCM, fail-closed). |
| P-174 | Zibal gateway | po, payment/zibal | have | have | P | Renter's own Zibal merchant key, encrypted. |
| P-175 | Card-to-card with admin approve/reject | h userPaySub | have | have | P | Card-to-card with admin approve/reject. Dedup on (method, ref) fixes the old double-credit. |
| P-176 | TON / TRON wallet manual payments | h | have | have | P | TON / TRON manual payment with admin confirm. |
| P-177 | Stars | mod GatewayStars | have | have | P | Telegram Stars: sendInvoice currency XTR with empty provider_token; refundStarPayment (BOTAPI_FACTS.md). Lane P: needs the Stars sniffer (internal/stars) until the SDK decodes pre_checkout_query / successful_payment. |
| P-178 | Merchant ids, card number, wallet addresses in settings | am pay page | have | have | P | Merchant keys encrypted; card number and wallet addresses are public payee details, plain settings. |
| P-179 | Admin notified of payment requests | h notifyAdminsPayment | have | partial | P | Admins with permission are notified of pending payments. Lane P: bot notifies admins with manage_users (Confirm/Reject buttons); panel shows a waiting count and queue, no push. |

### 1.12 Matrix counts

Counted from the tables above by script (see section 7 for the command). Rows with a letter suffix count individually.
Regenerated 2026-11-03, after Lane G: the table had still held the 2026-11-01 audit numbers while the rows themselves were updated lane by lane, so it understated what is built by a wide margin. Rerun the script after every edit.

| Area | rows | BOT have | partial | missing | oos | PANEL have | partial | missing | n/a |
|---|---|---|---|---|---|---|---|---|---|
| 1.1 Authoring: codes and items | 18 | 16 | 1 | 0 | 1 | 14 | 2 | 0 | 2 |
| 1.2 Per-code edit menu (every button of `kbCodeAdvanced`) | 19 | 14 | 0 | 5 | 0 | 13 | 0 | 5 | 1 |
| 1.3 Delivery rendering | 14 | 12 | 1 | 1 | 0 | 9 | 1 | 1 | 3 |
| 1.4 Locks (join gates) | 18 | 16 | 0 | 0 | 2 | 13 | 0 | 0 | 5 |
| 1.5 Folders | 6 | 6 | 0 | 0 | 0 | 5 | 0 | 0 | 1 |
| 1.6 Users and access | 13 | 9 | 0 | 3 | 1 | 9 | 0 | 3 | 1 |
| 1.7 User-facing menu and texts | 22 | 16 | 1 | 3 | 2 | 10 | 0 | 2 | 10 |
| 1.8 Broadcast | 11 | 10 | 0 | 1 | 0 | 9 | 0 | 1 | 1 |
| 1.9 Settings, bulk tools, payments | 8 | 6 | 1 | 1 | 0 | 6 | 1 | 0 | 1 |
| 1.10 Backup and storage channel | 4 | 3 | 0 | 0 | 1 | 4 | 0 | 0 | 0 |
| 1.11 Payments and subscriptions | 10 | 10 | 0 | 0 | 0 | 9 | 1 | 0 | 0 |
| **Total** | **143** | **118** | **4** | **14** | **7** | **101** | **5** | **12** | **25** |

---

## 2. Panel gap list

Everything the new BOT already does (or the DB already holds) that the PANEL cannot do. Each verified in `internal/web/web.go` route list or `web/src`.

| # | Gap | Evidence |
|---|---|---|
| G-1 | Cannot create a code. Only `/newcode` in Telegram. | Routes: no `POST /api/codes`. PUT 404s on an unknown slug (`loadCode`). |
| G-2 | Cannot add items to a code (only `/attach`). | `codeUpdate` has no items; `itemView` is read-only. |
| G-3 | Cannot remove, reorder, or edit the caption of an item. | Same. `SaveCode` replaces items in one transaction, so the store is ready. |
| G-4 | Cannot rename a code's slug. | Slug is the key in PUT; also absent in the bot. |
| G-5 | Folders: nothing. Table `folders` and `codes.folder_id` exist, `codeView` omits the folder, store has no folder function, no route. | `grep` of store function list. |
| G-6 | Code list capped at 200 newest, search is client-side over those 200 (`Codes.tsx` filters `all`). With more than 200 codes the older ones cannot be opened from the panel. | `Store.Codes(ctx, 200)`, `Codes.tsx:24-25`. |
| G-7 | Deep link (`t.me/<bot>?start=<slug>`) is not displayed or copyable anywhere in the panel. The panel knows `bot_username`. | grep `start=` in `web/src`: none. |
| G-8 | No "send this code to me" test button. `Messenger` only has `SendMessage`. | `web.Messenger`. |
| G-9 | No per-code analytics: deliveries per day, unique users, per-lock conversion for this code. Dashboard has top codes only. | `Store.TopCodes`; no per-code query. |
| G-10 | Backup: download only, no restore, truncated silently at 500 codes. | `h.store.Codes(ctx, 500)` in `backup`. **Closed by Lane G:** `internal/web/backup.go` streams `store.WriteBackup` (codes paged, no cap) and adds preview/restore plus the storage channel; the old `backup.go` is gone. |
| G-11 | **Closed by Lane D (Texts and menu page).** Settings page edits only the welcome text and offered slots. No help/support/menu texts (nothing to edit yet in the bot either). | `settingsView`. |
| G-12 | Lock titles and links are editable only inside a code's editor and are keyed `lock.<chat>` in `settings`. No lock library, no orphan cleanup, no "this chat is used by N codes". | `putCode`. **Fixed in Lane C:** the lock library page shows usage per chat and `DeleteLock` cleans `lock.<chat>` unless a code still uses the chat. |
| G-13 | Entitlement is displayed but cannot be set (and the bot cannot honour it). Stays read-only and hidden until Lane P. | `viewCode`, `bot.collect`. |
| G-14 | Broadcast: text + one URL button only. The bot's `/broadcast` cannot set button or auto-delete. No cancel of auto-delete messages in flight, no preview, no test-send-to-me. | `broadcastCreate`. | **Closed by Lane E** (kinds, pin, delete-now, bot options, live status).
| G-15 | Users: cannot see which codes a user received, cannot reset a user's counts. | `getUser`. |
| G-16 | Admins page can grant `users`; the bot's `/admin add` cannot (and rejects the word `users`). Reverse gap but the same root: two surfaces drifted. | `admin.go cmdAdmin`. |
| G-17 | Pause is on the Status page only; no scheduled pause. | minor |
| G-18 | No audit log for destructive actions (delete code, ban, cancel broadcast). Not in old either; listed because a panel with bulk tools needs it. | New. |

The bot-side gaps are the matrix rows with BOT = missing.

---

## 3. Decisions (owner, 2026-11-01)

Every decision below is DECIDED. Where the owner said nothing different, the recommendation written under it was taken.

| ID | Status | Outcome |
|---|---|---|
| D-01 | DECIDED (revised by the owner) | The uploader MAY sell paid access to its own end users with the renter's own gateway keys. Lane P. |
| D-02 | DECIDED (owner) | No fake counters, no fake seen/react gates. Real counts only; real like/dislike default off. |
| D-03 | DECIDED (recommendation) | Report button yes; like/dislike yes, default off. |
| D-03b | DECIDED (owner) | User uploads with admin approval: YES, built last (Lane H, 0012). |
| D-04 | DECIDED (recommendation) | No ad rotation or `Ad` table; start buttons plus a delivery-footer URL row. |
| D-05 | DECIDED (recommendation) | No second-bot token. Lock kind `link` (button only). |
| D-06 | DECIDED (owner) | BOTH instance-wide locks (mandatory/optional plus a member cap) AND per-code locks. |
| D-07 | DECIDED (owner, overturned 2026-11-08) | Build the inline Telegram admin panel (docs/bot-ux-spec.md). The old decision (web panel only) is withdrawn. Admin menus are inline; the user menu stays a reply keyboard because renters configure its buttons; old slash commands stay forever as hidden shortcuts. |
| D-08 | DECIDED (recommendation) | No username search (UP-10). |
| D-09 | DECIDED (recommendation) | newest/popular/top with real counts, ungated codes only, per-list toggles, default off. |
| D-10 | DECIDED (recommendation) | Storage channel: build (Lane G), default off. |
| D-11 | DECIDED (recommendation) | Restore: same-token and other-token modes, never silent. |
| D-12 | DECIDED (recommendation) | `max_total_deliveries` on codes (column in 0005, enforcement Lane B). |
| D-13 | DECIDED (recommendation) | Caption editing accepts Telegram-subset HTML, sanitised to entities. |
| D-14 | DECIDED (recommendation) | Panel "attach" is the send-it-to-the-bot flow; no browser upload in v1. |

### D-01. Payments and subscriptions: the uploader sells access itself (DECIDED, revised)

Owner, 2026-11-01: "Some bots sell their own products, that's not our business; we only sell the bot subscription." So the uploader MAY sell paid access to its own end users: plans and subscriptions, Zarinpal, Zibal, card-to-card with admin approve/reject, TON/TRON manual, and Telegram Stars.

Rules that make this safe (they replace the old "build nothing" recommendation):

- It uses the RENTER'S OWN gateway credentials. A merchant key is a secret the renter hands the bot: AES-256-GCM at rest, key from the host env, and a write is REFUSED when the key is absent (fail-closed, no plaintext fallback; README section 6).
- Platform money is never involved. The product still never talks to the wallet or to creator (PC-08 boundary unchanged). The renter's customers pay the renter; the platform sees none of it.
- Card number and wallet addresses are public payee details shown to payers, not secrets; they live in plain settings. Merchant ids/keys are the secrets.
- No secret in any log line, including gateway callbacks.
- The existing seam is kept and now fed by the bot's own tables: `codes.entitlement` names the access a code needs, and `gate.Evidence.Entitled` is set by an evidence provider (`RegisterEvidenceProvider`) that reads the bot's subscription/purchase tables. `gate.Decide` is unchanged.

What the old bot did (for Lane P to match or improve):

- Plans: `SubPlan{name, price, days, is_active, sort_order}`, created by `/plans -> name:price:days`; price in Toman.
- Methods shown only if the matching setting was `true`; if none, card-to-card was the fallback.
- Zarinpal / Zibal: merchant id in settings, `Request(amount rial, description, callback)` then the user pressed "I paid", `Verify`. Payment row `{user, plan, gateway, amount, status pending/confirmed/failed, authority, tx_hash, card_ref}`.
- Card / TON / TRON: payment row pending, all admins pinged with Confirm/Reject; confirm calls `SetUserSub(tgID, plan, days)` and notifies the user.
- Entitlement effect: `user.sub_expires_at`. Gates: global `sub_required`, per-code `sub_required`, `free_downloads` quota, admin could set a user's plan by hand.
- Old weaknesses Lane P must not copy: merchant ids, card numbers and wallets in PLAINTEXT settings; no dedupe of "I paid" clicks (the vpn-bot fixed this with a partial unique index on `(gateway, ref_code)`, copy that); Stars were a toggle with no flow.

Lane P is section 4.1. It replaces the old Lane X (entitlement), which is gone: there is no platform `entitlement/v1` to wait for. `rules/17-uploader.md` UP-01 still says the bot "does not move money"; it needs the matching edit (the rule file is outside this directory, flagged for the supervisor).

### D-02. Fake like / download / view counters and fake "seen / react" gates (DECIDED)

Old: admin typed any number for likes/downloads/views; views were appended to the caption as "N views"; `force_seen` / `force_react` showed a screen of buttons whose click did nothing but unlock (no real check).

Recommendation: do not build. They mislead end users, the unlock gates add friction and prove nothing (a real reaction gate would need `message_reaction` updates, which Telegram only delivers for chats where the bot is admin; for private chats the Bot API spec does not say, see BOTAPI_FACTS.md), and they hurt the platform's credibility if customers' audiences complain. Offer instead real numbers: real delivery count (from `deliveries`) shown to the admin, and optionally real like/dislike (P-46, Lane D). If the owner insists on vanity numbers, the cheapest honest variant is a `display_offset` field rendered in the panel only, never to end users.

### D-03. Real like/dislike and report buttons (DECIDED)

Recommendation: build report (P-47) yes, like/dislike yes but default off. Both need callbacks and a small table; they are the only way to see audience reaction.

### D-03b. User uploads (users send files, get a code) (DECIDED)

Old: setting `user_upload`; a user sent any media, the bot created a code (pending unless `auto_approve_files`), pinged admins with approve/reject, told the uploader on decision. Menu button "upload".

Risks: the bot becomes a free file host for anyone (illegal content, abuse), the renter's token is the one that gets reported, storage grows unbounded, no per-user quota in old.

Recommendation: build it as opt-in (default off), last (Lane H), with: mandatory admin approval (no auto-approve), per-user daily cap and size cap, uploader may be banned from uploading only, rejected file deleted, and an explicit warning in the panel when enabling. If the owner wants a smaller first release, skip it.

### D-04. Ads injected after delivery (`Ad` model) (DECIDED)

Old: renter-defined rotating text ads with a URL button, posted after the files.

Conflict: not a rule violation, but it competes visually with platform sponsor buttons (UP-11) and with the future ads system. Recommendation: replace with "start buttons" (P-110) plus an optional delivery-footer URL-button row; skip rotation and the `Ad` table.

### D-05. Bot-token lock (second bot) (DECIDED)

Old: lock kind "bot" took the second bot's token (encrypted at rest) and a `check_bot` flag. In practice enforcement skipped it (`checkForceJoin` ignored bot/link kinds), so it was a display button.

Recommendation: drop token storage (UP-06 would require AES-GCM and the platform key; no real benefit). Provide kind `link` (button only, never verified) for "start my other bot".

### D-06. Global locks and member cap (DECIDED)

Old locks were instance-wide. New locks are per-code. Recommendation: add instance-wide locks (table, Lane C) merged into the gate like `Sponsored`, with `mode` (mandatory/optional) and `member_cap` driven by the existing `memberships` table. Keep per-code locks. Owner should confirm they want both.

### D-07. Inline Telegram admin panel (DECIDED, owner, overturned 2026-11-08)

Old: full inline menu. New README says buttons "instead of commands" (step 8). The first recommendation was not to rebuild the inline panel (the web panel as the only control surface). **The owner overturned that on 2026-11-08: build it.** Admin menus are inline buttons that edit one menu message (docs/bot-ux-spec.md, rules/22-bot-ux.md); the user menu stays a reply keyboard because renters configure its buttons; every slash command stays as a hidden shortcut (not in Telegram's command menu), and admins get a short extra command list in their own chat (`setMyCommands` with `BotCommandScopeChat`). The web panel remains the richer second surface. Foundation: `internal/bot/ui` (README there).

### D-08. Username search of users (DECIDED)

UP-10 forbids names. Keep id-only search. Recommendation: no change.

### D-09. User browse lists (newest, popular, top) (DECIDED)

Old "popular" ordered by the fake views. Recommendation: build newest/popular/top with real delivery counts, ungated codes only (UP-04), behind per-list toggles, default off.

### D-10. Storage channel (DECIDED)

Recommend build (Lane G). See section 6.

### D-11. Restore (DECIDED)

Recommend two modes: restore onto the same token (everything works) and restore onto another token (codes and gates restored, items marked stale unless they have storage-channel refs, UI says so before importing). Never silent.

### D-12. Global max-use per code (`once` / `limited`) (DECIDED)

Old had the model and enforcement but no UI. Recommendation: add `max_total_deliveries` on `codes` (nullable), because "first 100 people" is a common use. Cheap in Lane B/A. Owner decides.

### D-13. Caption editing format (DECIDED)

Entities are stored as JSON per item. Editing in the panel: accept Telegram-subset HTML, sanitise, convert to entities. Recommendation: yes.

### D-14. Panel uploads files? (DECIDED)

The panel cannot talk to Telegram in the user's name. Recommended mechanism: "send it to the bot" flow. The panel sets the admin's pending state (Redis `pending:<admin>`, already shared between web and bot via `uploader:<instance>:`) to attach-to-code and shows "Waiting for files - send them to @bot". Files get their `file_id` from the bot's own token (UP-05 safe). A multipart upload from the browser is possible later but hits Bot API size limits (cloud API: uploads about 50 MB; the README `TELEGRAM_API_BASE` self-hosted server lifts it) - do not do it in v1.

---

## 4. Build plan: parallel lanes

Migrations existing: 0001-0005 (0005 is Lane 0, done). Pre-assigned: 0006..0013 below (0013 is Lane P). Every new table copies the 0002 pattern verbatim: `instance_id text not null default uploader_current_instance()`, `enable` + `force row level security`, policy `<t>_tenant`, `grant ... to uploader_app`, composite FKs `(instance_id, id)`, and an `isolation_test` block. Every secret AES-256-GCM fail-closed. Only Lane P stores secrets (the renter's gateway keys); every other lane is secret-free.

### 4.0 Lane 0: seams and shared plumbing (DONE 2026-11-01)

Lane 0 changed structure and added columns/methods; the only user-visible differences are the four bug fixes listed under "Bugs fixed" and the new SDK methods. What was planned is below, then what was built and where it differs, then the recipe for a lane.

#### Plan (as written before the work)

0a. SDK `platform-sdk-go/tg` (separate repo path, new files only so it cannot conflict): `send_opts.go` (type `SendOpts{ParseMode, CaptionEntities, ProtectContent, ShowCaptionAbove, ReplyMarkup, Cover, ReplyTo}` and `SendFileOpts`), `copy.go` (`CopyMessage`, `CopyMessages`, `ForwardMessage(s)`), `chat_admin.go` (`PinChatMessage`, `CreateChatInviteLink`, `GetChat` already), `updates_ext.go` (`message_reaction` / `chat_member` types, `GetUpdatesFor` already exists), `media_group_ext.go` (protect, per-item parse). Message type gains `CaptionEntities`, `MediaGroupID` exists. Tests with the existing httptest style. Existing `SendFile` stays and calls the new one.

0b. Uploader seams: migration 0005, `internal/code` + `store.go` extended once, `internal/bot` registries and delivery pipeline, `pendingState` data, `internal/web` registrars, the frontend split, `isolation_test.d/`. README stays untouched by lanes; each lane writes `docs/lane-<x>.md` and the integrator folds them in.

#### What was built

**SDK (`platform-sdk-go/tg`, new files, `ext_test.go`)**

| File | Adds |
|---|---|
| `send_opts.go` | `MessageEntity`; `SendOpts{ParseMode, CaptionEntities, ProtectContent, ShowCaptionAbove, ReplyMarkup, Cover, ReplyTo}`; `(*Client).SendFileOpts(ctx, chat, kind, fileID, caption, SendOpts)`; `SendMessageOpts(ctx, chat, text, SendOpts)` (no parse_mode unless asked, so plain text stays plain). `SendFile` now calls `SendFileOpts`; its request is unchanged (tested). Options Telegram refuses are dropped per kind (`show_caption_above_media` only photo/video/animation, `cover` only video, no caption on sticker/video_note). |
| `copy.go` | `MessageID`, `CopyOpts`, `CopyMessage`, `CopyMessages` (ids 1..100, strictly increasing, checked client-side; no reply_markup), `ForwardMessage`, `ForwardMessages`. |
| `chat_admin.go` | `PinChatMessage`, `UnpinChatMessage`, `InviteLinkOpts`, `CreateChatInviteLink`. |
| `updates_ext.go` | `Update*` kind constants, `DefaultUpdates`, `ReactionType`, `MessageReactionUpdated`. `Update.MessageReaction` and `Message.Entities/CaptionEntities` are the only edits to `tg.go`. |
| `media_group_ext.go` | `InputMediaExt` (parse mode, entities, caption-above, cover), `SendMediaGroupExt(ctx, chat, media, protect)`. No reply_markup: the API has none (BOTAPI_FACTS.md). |

**Migration `0005_code_options.sql`** (additive, no new table so no new policy; RLS and grants already cover `codes` and `code_items`)

| Column | Lane | Meaning |
|---|---|---|
| `codes.protect_content bool not null default false` | B | send with protect_content |
| `codes.max_total_deliveries int null check (>0)` | B (D-12) | global cap; NULL none |
| `codes.sort_order int not null default 0` | A, F | manual list order |
| `code_items.caption_entities jsonb not null default '[]'` (array check) | B | caption formatting as MessageEntity JSON |
| `code_items.cover_file_id`, `cover_unique_id`, `cover_token_fingerprint` (all three or none, fingerprint length 16) | B | video cover, with its own token fingerprint (UP-05) |
| `code_items.storage_chat_id`, `storage_message_id` (both or neither) | G | copy in the storage channel |
| `code_items.caption_above bool not null default false` | B | show_caption_above_media |

Domain (`internal/code`): `Item` gains `CaptionEntities []Entity`, `CaptionAbove`, `Cover` (`FileID, FileUniqueID, TokenFingerprint`), `Storage` (`ChatID, MessageID`); `Gates.MaxTotalDeliveries`; `Code.ProtectContent`, `Code.SortOrder`. `Validate` enforces every rule above before the database does. `store.go`: `SaveCode`, `scanCode` (now takes optional extra destinations, used by the `Codes` listing), `codeColumns`, `loadItems` extended ONCE; no lane edits them again. Tests: store round trip, defaults, cross-instance, invalid options; domain validation; `isolation_test.d/0005_code_options.sql`.

**Bot (`internal/bot`)** new files `telegram.go`, `store_iface.go`, `registry.go`, `pending.go`, `deliver.go`; `bot.go`, `admin.go`, `state.go` edited. Tests `registry_test.go`, `pending_test.go`.

**Web (`internal/web`)** `registry.go` (registrars, `storeAs`, `ext`, `FileSender`); `insights.go` split into `stats.go`, `members.go`, `broadcast.go`, `backup.go`. `Options.Ext map[string]any`. Tests `registry_test.go`.

**Frontend (`web/src`)** `api/core.ts` (`call`, `ApiError`), `api/insights.ts`, `routes.ts`, `slots.tsx`, `i18n/fa.ts`, `vite-env.d.ts`; every page moved to `pages/<name>/` with a `route.tsx`; slot registries `pages/codes/slots.tsx` and `pages/settings/slots.tsx`.

**Migrations dir** `isolation_test.sql` became `isolation_test.d/0001_core.sql`; new `isolation_test.d/0005_code_options.sql` and `run_isolation.sh`.

Differences from the plan (deliberate):

- `pendingState.data` is a canonical-JSON `string` with `Get/With/Map`, not a Go `map`, so the struct stays comparable with `==` (the existing `state_test` compares it). The Redis wire carries a real `data` map and, for lane kinds, the kind NAME (a number assigned at registration would change when a lane is added).
- `Messenger.SendFile` is not added to the web `Messenger` interface (that would break every fake). `web.FileSender` is an optional interface asserted with `h.fileSender()`; `*tg.Client` already satisfies it.
- Slot registry file is `pages/codes/slots.tsx` (JSX), not `.ts`. Contributions are files dropped in `pages/<page>/slots/`, so even the "one line" edit of a registry file is not needed.
- `allowed_updates`: NOT widened. Per the supervisor and BOTAPI_FACTS.md (chat_member, message_reaction need explicit listing and an admin bot), no handler exists, so the list is the original three. `RegisterUpdateHandler` is the hook: registering a handler is what adds its kinds.
- Delivery steps are a registered list (`DeliveryStep{Stage, Order}`) rather than an interface with before/send/after methods, plus `ItemFallback` for Lane G.
- Store tests need `go test -p 1`: the bot, store and web packages share one test database and instance ids, and run in parallel by default.

#### Bugs fixed on the way

- `/admin add` can now grant `users` (usage text updated).
- `/info` HTML-escapes the title.
- Broadcast text and `/msg` text are HTML-escaped before the HTML-parsing send (admin plain `<` or `&` no longer 400).
- `allowed_updates` has a hook and no new entries (see above).

#### Not changed (still open, as planned)

B1 (backup truncation, Lane G), B4, B5, B6, B7: the entitlement field is already read-only in `putCode` (`codeUpdate` has no such field and the load/save keeps it), so nothing could set it; Lane P owns the real feature.

### 4.0.1 How a lane plugs in (one recipe)

1. **Migration.** Take your pre-assigned number. Copy the 0002 pattern verbatim for any new table: `instance_id text not null default uploader_current_instance()`, `enable` + `force row level security`, policy `<t>_tenant`, `grant ... to uploader_app`, composite FKs `(instance_id, id)`. Add `migrations/isolation_test.d/NNNN_name.sql` (copy `0005_code_options.sql`: set instance A, write, assert B sees nothing, clean up). Never edit `SaveCode`, `scanCode`, `codeColumns` or `loadItems`; the shared columns are already there.
2. **Domain.** Pure logic in `internal/code` (new file) or a new package. No Telegram, no database (UP-07).
3. **Store.** New file `internal/store/<lane>.go` with methods on `*Store`. Do not add to the bot's or web's central interfaces.
4. **Bot.** New files in `internal/bot/`, each with an `init()` that registers:

```go
func init() {
    RegisterCommand("title", Command{Perm: admin.ManageCodes, Run: cmdTitle})          // /title
    RegisterCallback("fo:", Callback{Run: foCallback})                                  // buttons "fo:<arg>"
    RegisterMessageHook(MessageHook{Name: "menu", Order: 50, Run: menuHook})            // before redeem
    RegisterAttachStep(AttachStep{Name: "entities", Order: 10, Run: captureEntities})   // while attaching
    RegisterEvidenceProvider(EvidenceProvider{Name: "globallocks", Order: 10, Run: ...})// gate evidence
    RegisterDeliveryStep(DeliveryStep{Name: "buttons", Stage: StageAfter, Order: 200, Run: ...})
    RegisterItemFallback(ItemFallback{Name: "storage", Order: 10, Run: ...})
    RegisterUpdateHandler(UpdateHandler{Name: "chatmember", Allowed: []string{tg.UpdateChatMember}, Run: ...})
    kind := RegisterPending("upload_wait", func(ctx, b, m, st) bool { ... })            // own conversation state
}
```

Signatures (all in `internal/bot/registry.go`, `deliver.go`, `pending.go`):

| Registry | Registration | Callback shape |
|---|---|---|
| command table | `RegisterCommand(name string, Command{Perm admin.Permission; Public bool; Run func(ctx, *Bot, CmdContext) string})` | `CmdContext{Msg, Chat, User, Admin, IsAdmin, Args, Rest}`; return "" when you replied yourself. Non-admins and admins without `Perm` get "unknown command". |
| callback routes | `RegisterCallback(prefix string, Callback{Perm; Run func(ctx, *Bot, CallbackCtx) CallbackAnswer})` | prefix is `word:`; `CallbackCtx{Query, Chat, MessageID, User, Admin, IsAdmin, Arg}`; the dispatcher answers the query with `CallbackAnswer{Text, Alert}`. `check:` is the core's. Telegram caps callback data at 64 bytes. |
| message hooks | `RegisterMessageHook(MessageHook{Name; Order int; Run func(ctx, *Bot, *tg.Message) bool})` | after commands and pending state, before redeem; `true` consumes the message. |
| attach steps | `RegisterAttachStep(AttachStep{Name; Order; Run func(ctx, *Bot, *tg.Message, *code.Item) error})` | mutate the item before it is saved; an error is logged, the upload still succeeds. B (order 10) before G (order 20). |
| evidence providers | `RegisterEvidenceProvider(EvidenceProvider{Name; Order; Run func(ctx, *Bot, code.Code, user int64, *gate.Evidence) (unverifiable bool)})` | after the built-in collection. Lane C appends instance-wide chats, Lane P sets `Entitled`. |
| delivery steps | `RegisterDeliveryStep(DeliveryStep{Name; Stage StageBefore\|StageSend\|StageAfter; Order; Run func(ctx, *Bot, *Delivery)})` | core steps: `items` (Send, 0), `warn` (After, 100), `record` (After, 900). A Lane B sender uses Send with `Order < 0` and sets `d.ItemsDone`. `d.Skip` stops a Before step's delivery; `d.Sent` are the ids auto-delete removes. |
| item fallback | `RegisterItemFallback(ItemFallback{Name; Order; Run func(ctx, *Bot, *Delivery, code.Item, error) (tg.Message, bool)})` | Lane G: copy from storage on `IsBadFileID`. |
| update handlers | `RegisterUpdateHandler(UpdateHandler{Name; Allowed []string; Run func(ctx, *Bot, tg.Update) bool})` | `Allowed` is added to `allowed_updates` ONLY by registering. |
| pending kinds | `RegisterPending(name string, PendingHandler) pendingKind`; `b.setPending(ctx, user, pendingState{kind: k}.With("key","val"))` | handler `func(ctx, *Bot, *tg.Message, pendingState) bool`; read with `st.Get("key")`. |
| extra Telegram methods | extension interfaces in `telegram.go`: `Copier`, `Pinner`, `LinkMaker`, `ChatLooker`, `OptSender`, `UpdatesFor`; accessors `b.copier()` etc. | a fake implements only what its test needs. |
| extra store methods | declare your own interface; `storeAs[T](b)` | the composed `Store` in `store_iface.go` stays the core's. |

Registration is init-time. A duplicate or malformed registration panics at start-up (and in `go test`), so two lanes cannot silently shadow each other. Command names must not collide with the core's switch (`legacyCommand`).

5. **Web API.** New file `internal/web/<lane>.go`:

```go
type folderStore interface{ Folders(ctx context.Context) ([]store.Folder, error) }   // yours, narrow
func init() { registrars = append(registrars, registerFolders) }
func registerFolders(h *Handler, mux *http.ServeMux) {
    fs, ok := storeAs[folderStore](h)
    if !ok { return }                       // a fake store without it: no routes
    mux.HandleFunc("GET /api/folders", func(w http.ResponseWriter, r *http.Request) { ... })
}
```

Helpers in scope: `h.require(w, r, admin.X)`, `h.requireAny`, `h.loadCode`, `h.detail`, `reply`, `fail`, `decode`, `adminOf`, `ext[T](h, "key")` (a dependency the host put in `Options.Ext`), `h.fileSender()`. `cmd/uploaderd/main.go` gets at most one line (`Ext: map[string]any{...}`) per lane that needs a non-store dependency.
6. **Frontend.**
   - API: `web/src/api/<lane>.ts`, `import { call } from './core'`, export types and functions. Never edit `api.ts`.
   - Page: `web/src/pages/<name>/` with your components and a `route.tsx` default-exporting a `PageRoute` (or an array): `path` or `match`, `perm`, optional `nav{label, icon, order, phone, hint}`, `element(params)`. Navigation, the More page and the permission guard come from it. Exact paths win over `match`.
   - Contribute to a shared page: add one file `pages/codes/slots/<lane>.tsx` (or `pages/settings/slots/`) default-exporting `{slot: 'cards' | 'actions' | 'after', order, render(ctx)}`.
   - Text: `web/src/i18n/<lane>.ts` default-exporting `{ 'English sentence': 'فارسی' }`.
   - Build: `cd web && npm ci && npm run build` (updates the embedded `internal/web/dist`).
7. **Docs.** `docs/lane-<x>.md`; the integrator folds it into the README.
8. **Verify.** `go build ./... && go vet ./... && go test -p 1 ./...` with `UPLOADER_TEST_DSN`/`UPLOADER_TEST_OWNER_DSN` set (README section 9), `migrations/run_isolation.sh <app dsn>`, and the web build with no TypeScript errors.

### 4.1 Lanes (all start after Lane 0)

Files named are NEW files unless stated. "Shared hook" means one line in a registry file already provided by Lane 0.

#### Lane A: Code authoring (bot + panel)

Features: P-01 (panel), P-02 (UX), P-03, P-04 (panel), P-05, P-06, P-07, P-08 (bot), P-14, P-15, P-17, P-32, P-35, G-1..G-4, G-6, G-7, G-8, G-9.
Migration: none (0005 columns). `settings` keys: `code_prefix`.
Store: `internal/store/code_edit.go` (`AddItem`, `RemoveItem(position)`, `ReorderItems(order []int)`, `SetItemCaption`, `NextFreeSlug(prefix)`, `CodesPage(query, after, limit)` keyset, `DeliveriesForCode(code, days)`). These call into `SaveCode`'s transaction helper; no edit of `SaveCode`.
Bot: `internal/bot/cmd_authoring.go` (`/newcode` without slug -> random; `/title`, `/caption`, `/rm <code> <n>`, `/move <code> <from> <to>`, `/link <code>`, `/codes [page]`), `attach_album.go` (collapse album replies using `MediaGroupID`).
Web API: `internal/web/codes_edit.go`: `POST /api/codes`, `POST /api/codes/{slug}/items/attach-request` (sets Redis pending), `GET /api/codes/{slug}/attach-status`, `PUT /api/codes/{slug}/items/order`, `DELETE /api/codes/{slug}/items/{pos}`, `PUT /api/codes/{slug}/items/{pos}` (caption), `POST /api/codes/{slug}/send-me` (needs a file sender: `h.fileSender()`, the optional `web.FileSender` Lane 0 added; `*tg.Client` satisfies it), `GET /api/codes?q=&after=` (keyset, server-side search), `GET /api/codes/{slug}/stats`.
Panel: `pages/codes/` (new files: `NewCode.tsx`, `Items.tsx`, `route.tsx` for `/codes/new`), edits `Code.tsx` and `Codes.tsx` (A owns them). `api/codes.ts`.
Tests: store tests for each new function on real Postgres with RLS (two instances, no leak); `NextFreeSlug` collision; web tests with a fake store for each route plus permission matrix (manage_codes required, view_stats for stats); pending-state race (attach request from web, file arrives in bot); reorder preserves file_ids and fingerprints.

#### Lane F: Folders

Features: P-34, P-80a..f, G-5.
Migration `0006_folders.sql`: `folders.sort_order int not null default 0`, `folders.updated_at`, index `(instance_id, parent_id, sort_order)`; check no cycle via trigger or application rule (depth limit 5).
Store: `internal/store/folders.go` (`CreateFolder`, `RenameFolder`, `DeleteFolder(mode)`, `Folders(parent)`, `MoveCode`, `FolderTree`). Domain: `internal/code/folder.go`.
Bot: `cmd_folders.go` (`/folder new|rename|rm|ls`, `/move`-to-folder), `user_folders.go` (callback prefix `fo:` browse, ungated-visibility rule: lists show codes whose gates the viewer can see exist; decision: show folder only if it has at least one ungated code, otherwise the existence of gated content leaks, UP-04).
Web API: `internal/web/folders.go` (`GET|POST /api/folders`, `PUT|DELETE /api/folders/{id}`, `PUT /api/codes/{slug}/folder`). Panel: `pages/folders/` plus a folder picker component placed inside `Code.tsx` via a slot export (`CodeFolderField`) that Lane A's `Code.tsx` imports: agree that A adds one line `<CodeSlots />`.
Tests: cycle prevention, delete with children in each mode, cross-instance parent FK (composite FK) must fail, RLS isolation block in `isolation_test.d/0006_folders.sql`, visibility leak test for user browsing.

#### Lane B: Delivery rendering (the file-sending path)

Features: P-07 (render), P-09, P-12 (global cap), P-20, P-33, P-36, P-39, P-40, P-41, P-42, P-43, P-44, P-90.
Migration `0007_delivery.sql`: `preview_chats(instance_id, chat_id, title, created_at)`; settings keys `signature`, `signature_on`, `remove_links`, `defaults.protect`, `defaults.autodel_sec`, `defaults.autodel_min` (rollback compatibility), `warn.text`, `warn.off`, `warn.keep` (no table).
Domain: `internal/code/render.go` (pure: given code + signature + defaults produce a `[]sendPlan` of albums/single sends with captions, entities, cover, protect), tested without Telegram.
Bot: `deliver_render.go` (pipeline step: album grouping per Telegram rules, entities, `protect_content`, `cover` for videos, `show_caption_above_media`), `attach_entities.go` (message hook capturing `caption_entities` at upload; SDK `Message` gains the field in Lane 0), `cmd_delivery.go` (`/protect`, `/signature`, `/defaults`, `/preview`).
Store: `internal/store/delivery_opts.go`, `previews.go`, `global_cap.go` (`CountDeliveries(code)` for the cap).
Web API: `internal/web/delivery.go` (`PUT /api/codes/{slug}/delivery` with protect, cap, cover/ caption-above per item; `GET|PUT /api/settings/delivery`; `GET|POST|DELETE /api/previews`). Panel: `pages/settings/Delivery.tsx` (new) and a "Delivery" card exported from `pages/codes/DeliveryCard.tsx` mounted by Lane A's `Code.tsx` through the same slot.
Tests: render golden tests (10-item album splits to 10; 11 items -> 10+1; documents + photo -> two groups; voice/sticker/video_note sent alone), entity round trip, protect flag in the outgoing request (fake HTTP), cover only on video, cap enforcement under concurrency (two deliveries racing at cap-1 must yield one) using a `select ... for update`/advisory lock.

#### Lane C: Locks

Features: P-22, P-61, P-62, P-63, P-65, P-66, P-67, P-69, P-71, P-73, G-12.
Migration `0008_locks.sql`: `instance_locks(instance_id, chat_id bigint, kind text check in ('chat','link'), mode text check in ('mandatory','optional'), title, url, member_cap int, active bool, created_at, primary key(instance_id, chat_id|link id))`; `lock_notifications(instance_id, chat_id, telegram_id, notified_at)` (dedupe leave notices).
Store: `internal/store/locks.go` (`LockLibrary`, `UpsertLock`, `DeleteLock` removes `lock.<chat>` setting, `UsageCount`, `JoinsSince`), reuse `memberships`.
Bot: `bot_locks.go` (extend `collect` through the pipeline hook Lane 0 provides: `evidenceProviders []func(ctx, code, user, *gate.Evidence)`; instance-wide required chats appended like `Sponsored`), `cmd_locks.go` (`/gl add|rm|ls|cap|mode`, accepts `@username` via `GetChat`, forwarded channel post via `ForwardFromChat`, validates the bot is admin using `getChatMember(bot)` before saving), `chat_member.go` (switch the polling to `GetUpdatesFor` including `chat_member`, `my_chat_member`; registering the `UpdateHandler` adds `chat_member`/`my_chat_member` to the polled kinds), leave notice.
Gate: `gate.Decide` gains `Optional []int64` (displayed, never blocking) and global-cap auto-disable is done at write time in the store.
Web API: `internal/web/locks.go`. Panel: `pages/locks/` (library, usage, cap progress). 
Tests: gate tests for optional vs mandatory; cap reaching deactivates exactly once under concurrent joins; `@username` resolution with fake `getChat`; refuses a chat where the bot is not admin; leave-notice dedupe; RLS block.

#### Lane D: Discovery, user menu, texts, bulk, small user features

Features: P-18, P-45, P-46, P-47, P-49 (as footer buttons), P-51, P-86, P-87, P-100..P-110, P-113..P-119, P-150..P-153, G-11, G-15, G-18.
Migration `0009_discovery.sql`: `code_votes(instance_id, code_id, telegram_id, value smallint check in (-1,1), primary key(...), fk composite)`, `reports(instance_id, id, code_id, reporter, created_at, handled_by, handled_at, note)`, `audit_log(instance_id, id, actor, action, target, at)`, index `deliveries(instance_id, delivered_at)` if not covering.
Settings (keys, whitelist in code): `text.help`, `text.support`, `text.not_member`, `text.password`, `menu.<btn>.label`, `menu.<btn>.on`, `start.buttons`, `spam.delay_s`, `inline.on`.
Store: `votes.go`, `reports.go`, `audit.go`, `listing.go` (newest/popular/top, ungated only), `resets.go`.
Bot: `user_menu.go` (reply keyboard, label mapping, only when enabled), `user_lists.go`, `user_search.go` (text search via the same `Search`), `buttons_under_file.go` (like/dislike/report/resend through the delivery pipeline's `buttons` step; "resend" re-runs `redeem`, so gates and limits apply again), `cmd_users_extra.go` (`/resetdl`), `bulk.go` (typed-confirmation commands; also audit-logged).
Web API: `internal/web/texts.go`, `bulk.go`, `reports.go`, `audit.go`. Panel: `pages/texts/` (menu & texts), `pages/reports/`, `pages/tools/` (bulk with typed confirmation), `pages/members` gets a drawer extension via slot.
Tests: ungated-only listing test (create gated + ungated, assert gated absent), vote toggle atomicity (two concurrent presses), report fan-out to admins with permission filter, spam throttle with fake Redis, bulk commands require `manage_codes` and confirmation, audit rows written, text keys whitelist rejects unknown keys.

#### Lane E: Broadcast v2

Features: P-131, P-132, P-133, P-134 (bot side), P-136, P-137 (optional), P-139, G-14.
Migration `0010_broadcast_v2.sql`: `broadcasts.kind text not null default 'text' check in ('text','copy','forward','code')`, `src_chat_id bigint`, `src_message_id bigint`, `code_id text` (composite FK), `pin bool default false`; constraints per kind; `broadcast_messages` stays; add `broadcasts.delete_requested_at`.
Store: edits `broadcasts.go` is owned by E alone (no other lane touches it).
Bot: `broadcast_kinds.go` (sender per kind using `copyMessage` / `forwardMessage` / delivery of a code's items; `copyMessage` returns only message_id, which is exactly what `broadcast_messages` needs), `cmd_broadcast2.go` (`/bc` then "send the message to broadcast" using a pending kind; keep `/broadcast <text>`). `sweepBroadcastDeletes` extended for delete-now.
Web API: `internal/web/broadcast2.go` (`POST /api/broadcasts` gains kind: text | code(slug); `POST /api/broadcasts/{id}/delete-messages`). Panel: edits `pages/broadcast/*` (E owns), adds a "broadcast a code" picker.
Tests: resume mid-run for each kind; 429 retry_after honoured per kind; copy of a deleted source -> failed not infinite; pin failure non-fatal; text broadcast now escapes plain text when `parse` is off (fix of the `<`/`&` 400).

#### Lane G: Storage channel, backup, restore

Features: P-50, P-160, P-161, P-162, P-163, G-10, bug B1.
Migration `0011_storage_restore.sql`: `restore_runs(instance_id, id, taken_from_instance, token_match bool, codes_created, codes_skipped, items_stale, created_by, created_at)`; storage columns already in 0005. Setting `storage.chat`.
Store: `store/restore.go` (transactional import: upsert by slug, conflict policy skip|overwrite), `store/storage_refs.go`.
Bot: `deliver_storage.go` (pipeline step: if `SendFile` returns `IsBadFileID` or item fingerprint differs AND item has storage ref -> `copyMessage` from storage chat; `DeliverableWith` accepts items with refs), `attach_storage.go` (message hook after Lane B's attach: `copyMessage` the admin's message into the storage chat, save ref; failures logged, upload still succeeds), `cmd_storage.go` (`/storage <chat>` verifies the bot is admin with post rights, `/backup`, `/restore` flow with document upload).
Web API: `internal/web/backup.go` (`GET /api/backup` paginated streaming, no 500 cap; `POST /api/restore/preview`, `POST /api/restore`; `GET|PUT /api/settings/storage`). Panel: `pages/backup/` (export, import with a dry-run summary that states how many items will be stale).
Tests: restore across tokens -> items stale unless storage ref (assert message text is the honest one), restore onto same instance idempotent, import file with another instance's id still lands only in this instance (RLS), 5k-code export streams without truncation, copy fallback chosen only on `IsBadFileID`, never when blocked/429.

#### Lane H: User uploads (D-03b approved by the owner; built LAST)

Features: P-91, P-92, P-93 (not built), P-105. **Backend and HTTP API built 2026-11-06 (docs/lane-h.md); panel page `pages/uploads/` built 2026-11-06.**
Migration `0012_uploads.sql`: `upload_requests(instance_id, id, telegram_id, kind, file_id, file_unique_id, token_fingerprint, caption, status pending|approved|rejected, decided_by, decided_at, created_at)`, `upload_quota(instance_id, telegram_id, day, count)`.
Bot: `uploads.go` (message hook; quota; notifies admins with approve/reject callbacks), approval creates a code via Lane A store functions. Panel: `pages/uploads/` queue with preview via send-me. Settings `uploads.on` (default off). Approval creates a code through Lane A store functions.
Tests: disabled by default; banned user cannot upload; quota atomic; approve idempotent; rejected file removed; RLS.

#### Lane P: Payments and subscriptions (D-01 revised; replaces Lane X)

Features: P-23, P-88, P-116, P-170..P-179. The uploader sells paid access to its own end users with the renter's OWN gateway credentials. Platform money (wallet, creator) is never involved; the product still never talks to the wallet.
Migration `0013_payments.sql` (new tables follow the 0002 pattern; secrets AES-256-GCM, fail-closed):
- `sub_plans(instance_id, id, title, price_minor bigint, currency text check in ('IRT','TON','TRON','XTR'), duration_days int, active bool, sort_order int)`;
- `payments(instance_id, id, telegram_id, plan_id fk, method check in ('zarinpal','zibal','card','ton','tron','stars'), amount_minor, status check in ('pending','confirmed','rejected','failed','refunded'), authority, external_ref, tx_hash, created_at, decided_by, decided_at)` with a partial unique index on `(method, external_ref)` where `external_ref <> ''` (a double "I paid" cannot credit twice);
- `subscriptions(instance_id, telegram_id, plan_id, starts_at, expires_at)`;
- `gateway_secrets(instance_id, method, ciphertext bytea, updated_at)`: the renter's merchant id/key, encrypted. The key comes from the host env; without it, writes are refused (README section 6). Card number and wallet addresses are plain settings (public payee details).
Seam: `codes.entitlement` (`any` or `plan:<id>`) is the requirement; an `EvidenceProvider` sets `gate.Evidence.Entitled` from `subscriptions`; `gate.Decide` is untouched and already returns `ReasonEntitlementRequired`.
Domain: `internal/pay/` (plan, price, state machine pending -> confirmed/rejected, idempotent confirm; pure).
Store: `store/payments.go`, `store/subscriptions.go`, `store/gateway_secrets.go` (encrypt/decrypt in one place).
Gateways: `internal/pay/zarinpal`, `internal/pay/zibal` (request/verify over HTTPS with the renter's key; a fake HTTP server in tests; the callback/"I paid" path verifies server-side, never trusts the client), card/TON/TRON manual (admins with `manage_users` get Confirm/Reject buttons), Stars (`sendInvoice` with `currency:"XTR"` and an EMPTY `provider_token`; `pre_checkout_query` answered; `successful_payment` confirms; `refundStarPayment` for refunds; see BOTAPI_FACTS.md). Needs `pre_checkout_query` in allowed_updates: registered through `RegisterUpdateHandler`, not edited into a list.
Bot: `cmd_pay.go` (`/plans`, `/plan add|rm|on|off`, `/grant <user> <plan>`, `/paywall <code> <plan|off>`), `user_pay.go` (callbacks `pay:` pick plan, pick method, "I paid"), `evidence_pay.go`.
Web API: `internal/web/payments.go` (`GET|POST|PUT|DELETE /api/plans`, `GET /api/payments?status=`, `POST /api/payments/{id}/confirm|reject`, `PUT /api/settings/payments` write-only for secrets, `PUT /api/codes/{slug}/paywall`). Panel: `pages/payments/` plus a paywall card in `pages/codes/slots/`.
Tests: no secret in a log line or an API reply (write-only); write refused without the key; confirm is idempotent under two concurrent admins; duplicate "I paid" credits once; expired subscription gates again; a code without entitlement never calls the provider; RLS block in `isolation_test.d/0013_payments.sql`.

### 4.2 Conflict matrix

| Shared file | Who edits | How |
|---|---|---|
| `internal/bot/bot.go`, `admin.go`, `state.go` | Lane 0 only | registries (`commandTable`, `callbackRoutes`, `messageHooks`, `evidenceProviders`, pending kinds) |
| `internal/bot/deliver.go` | Lane 0 creates; B, D, G add steps in their own files | pipeline |
| `internal/store/store.go` (`SaveCode`, `scanCode`, `codeColumns`) | Lane 0 only (all new columns land in 0005 together) | |
| `internal/store/broadcasts.go` | Lane E only | |
| `internal/web/web.go` | Lane 0 only | `registrars` |
| `internal/web/{stats,members,broadcast,backup}.go` | Lane D (stats, members), Lane E (broadcast), Lane G (backup) | split from `insights.go` in Lane 0 |
| `web/src/api.ts` | Lane 0 only | per-lane `api/<lane>.ts` |
| `web/src/App.tsx`, `routes.ts` | Lane 0 only | each page directory's `route.tsx` |
| `web/src/i18n.tsx` | Lane 0 only | per-lane `i18n/<lane>.ts` |
| `internal/bot/telegram.go`, `store_iface.go` | Lane 0 only | a lane declares its own extension interface in its own file |
| `cmd/uploaderd/main.go` | at most one `Ext` entry per lane that needs a non-store dependency | |
| `pages/codes/Code.tsx`, `Codes.tsx` | Lane A owns; B, C, F, P contribute cards by dropping a file in `pages/codes/slots/` | `pages/codes/slots.tsx` created by Lane 0 |
| `migrations/` | one number per lane (0005 L0 done, 0006 F, 0007 B, 0008 C, 0009 D, 0010 E, 0011 G, 0012 H, 0013 P); A has none | order-independent; each only creates its own objects. Isolation tests: one file per lane in `isolation_test.d/` |
| `README.md` | integrator at the end | lanes write `docs/lane-*.md` |
| `platform-sdk-go/tg` | Lane 0a only, new files | |

Suggested parallelism: Lane 0 is done; now A, F, B, C, D, E, G, P in parallel (8 lanes); H last (owner decided, D-03b). Merge order is free except G after B (G's attach hook runs after B's entity hook) and F's UI after A (slot).

### 4.3 Bugs to fix on the way (no owner decision needed)

- B1. Backup silently truncates at 500 codes. (Lane G)
- B2. `/admin add` cannot grant `users` and rejects the word. (fixed in Lane 0)
- B3. `cmdInfo` prints the title unescaped in HTML; broadcasts use HTML parse mode on admin plain text. (fixed in Lane 0; Lane E still owns richer broadcast kinds)
- B4. A delivery that fails after some items still counts toward the per-user limit (`RecordDelivery` runs when `len(sent) > 0`). Decide: count only complete deliveries. (Lane B)
- B5. Album members each trigger an "added" reply. (Lane A)
- B6. `lock.<chat>` keys leak on unlock. (Lane C)
- B7. `codes.entitlement` accepted by the schema but unsettable and ungated-by-Entitled: it stays read-only in the API (no field in `codeUpdate`) until Lane P. (Lane 0, done)

---

## 5. Telegram Bot API facts used

Verified on 2026-11-01 against Bot API 10.3 (August 24, 2026). The checked table, with anchors, is `BOTAPI_FACTS.md` in this directory; this file does not repeat it, so the two cannot drift. The earlier caveat that the facts were "unverified" no longer applies to anything in that table.

What the lanes depend on, in one place (details and anchors in `BOTAPI_FACTS.md`):

- `copyMessage` returns `MessageId` only; `copyMessages` keeps album grouping, takes 1-100 strictly increasing ids and has no reply_markup. Under a new token every delivery from the storage channel goes through copy (section 6).
- `sendMediaGroup` is 2-10 items, documents and audios group only with their own kind, and it has NO reply_markup: an album with buttons needs a follow-up message.
- `protect_content` is on the send methods, `copyMessage(s)`, `forwardMessage(s)` and `sendMediaGroup`. `show_caption_above_media` is on photo, video, animation and copyMessage, NOT on document or audio (the SDK drops it there).
- `cover` and `start_timestamp` exist on `sendVideo`.
- `chat_member`, `message_reaction` and `message_reaction_count` must be listed explicitly in `allowed_updates` and need the bot to be an administrator. Reactions set by bots are not delivered. Whether private chats deliver reactions is not stated by the spec, so the "must react" gate stays out (D-02). The core polls only message, callback_query and inline_query until a handler is registered (`RegisterUpdateHandler`).
- Stars: `sendInvoice` with `currency:"XTR"` and an EMPTY `provider_token`; `refundStarPayment(user_id, telegram_payment_charge_id)`; updates `pre_checkout_query` and `successful_payment` (Lane P).
- 429 carries `retry_after` seconds (the SDK's `APIError.RetryAfter`); `getChatMember` is guaranteed for other users only when the bot is an admin.

Other references: README sections 4, 5, 7.1, 8; rules `17-uploader.md` (UP-01..UP-13), `20-platform-contracts.md` (PC-08, PC-09); `platform-contracts/product/v1/product.go`.

---

## 6. The storage ("DB") channel, analysed

What it did: on every admin and user upload, `archiveToStorage` ran `Bot.Copy(storageChat, message)` and stored `(storage_chat_id, storage_msg_id)` on the file. At delivery, if sending by `file_id` failed and a ref existed, it did `Bot.Copy(user, storageMessage)` instead. Setting: `storage_channel` (private channel, bot admin).

Why it matters here (README section 5, UP-05): `copyMessage` addresses a message by `(chat_id, message_id)`, not by `file_id`. It therefore works under any bot token that is a member/admin of the channel. That makes content survive: a token change, a restore on a new bot, or a migration of the instance to another bot. It is the only mechanism in the whole design that makes a backup carry the actual files rather than dead pointers.

Costs and risks:
- `copyMessage` returns only the new `message_id`, never a `file_id`. The delivery cannot learn the new file_id, so every delivery under a new token goes through `copyMessage` (works, no extra user-visible difference). Optional later: re-ingest by forwarding to a chat and reading the resulting update (not required).
- It needs the renter to create a channel and make the bot an admin with post rights; verify with `getChatMember(bot)` before saving (the old code did not).
- Tenant isolation: refs are rows under RLS; the channel is the renter's. A hostile renter pointing at another renter's channel fails because the bot is not admin there. The bot must never copy FROM a chat id taken from user input.
- If the renter deletes channel messages, items die silently. Delivery must degrade to the honest "unavailable" message and surface a warning in the panel (`stale` flag already exists).
- Telegram `protect_content` on the channel or `has_protected_content` on the source can block copying (unverified for restricted channels).
- Rate: copy per item is one request, the same as `sendDocument`.

Recommendation: build (Lane G), optional per instance (setting `storage.chat`), default off. With it on, `DeliverableWith` treats an item as deliverable if it has a ref, and restore across tokens preserves everything.

---

## 7. How to reproduce the counts

The counts in section 1.12 are produced by a script reading the tables in this file. **Rerun it after every status edit** —
between 2026-11-01 and 2026-11-03 the rows were updated lane by lane while the table was not, and it ended up claiming 34 built
bot features where the rows said 118. This version prints the whole table, ready to paste over the old one:

```
python3 - <<'E'
import collections, re
BOT = ["have", "partial", "missing", "oos"]
PANEL = ["have", "partial", "missing", "n/a"]
text = open("PARITY.md", encoding="utf8").read().split("### 1.12")[0]
section, titles, counts = None, {}, collections.OrderedDict()
for line in text.splitlines():
    head = re.match(r"### (1\.\d+) (.+)", line)
    if head:
        section, titles[section := head.group(1)] = head.group(1), head.group(2).strip()
        counts.setdefault(section, {"rows": 0, "bot": collections.Counter(), "panel": collections.Counter()})
        continue
    if not re.match(r"\| (P-\S+) \|", line) or section is None:
        continue
    # a cell may contain an escaped pipe (`label\|url`), so do not split on those
    cells = [c.strip() for c in re.split(r"(?<!\\)\|", line.strip().strip("|"))]
    if cells[3] not in BOT or cells[4] not in PANEL:
        print("unknown status in", cells[0], cells[3], cells[4])
    counts[section]["rows"] += 1
    counts[section]["bot"][cells[3]] += 1
    counts[section]["panel"][cells[4]] += 1
print("| Area | rows | BOT have | partial | missing | oos | PANEL have | partial | missing | n/a |")
print("|---|---|---|---|---|---|---|---|---|---|")
tot = {"rows": 0, "bot": collections.Counter(), "panel": collections.Counter()}
for s, c in counts.items():
    tot["rows"] += c["rows"]; tot["bot"] += c["bot"]; tot["panel"] += c["panel"]
    row = [f"{s} {titles[s]}", str(c["rows"])] + [str(c["bot"][k]) for k in BOT] + [str(c["panel"][k]) for k in PANEL]
    print("| " + " | ".join(row) + " |")
row = ["**Total**", f"**{tot['rows']}**"] + [f"**{tot['bot'][k]}**" for k in BOT] + [f"**{tot['panel'][k]}**" for k in PANEL]
print("| " + " | ".join(row) + " |")
E
```
