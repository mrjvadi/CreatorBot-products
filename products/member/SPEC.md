# ربات ممبر (`products/member`) — spec, approved by the owner 2026-12-11

Code must meet `rules/25-code-quality.md`. Design page the owner saw: `design-review/member-ads/` (SPEC.md there has the owner's words).

## 1. What it is
A rented bot the customer makes **admin** in their channels. Their other bots (uploader, guardian, later the ads bot) ask it «این کاربر در این کانال هست؟», so those bots need not be in the channel. It is a customer product; the platform's own `memberbot` is a different thing and is not touched.

Telegram facts (core.telegram.org/bots/api): getChatMember is guaranteed only for an admin bot; `chat_join_request` needs `can_invite_users` and is an event only (requests made earlier are invisible); `chat_member`, `chat_join_request` must be listed in allowed_updates; `invite_link` on a join tells which link was used.

## 2. Rules (each one needs a test)
- M1 Four answers: `member`, `requested`, `absent`, `unknown`. `unknown` never lets anyone pass. `pass` = member, or requested when the channel accepts requests.
- M2 `accept_requests` per channel, default on. A request is forgotten when the user becomes a member/left/kicked, when Telegram says the user is `kicked`, or after 30 days.
- M3 A channel is registered only when the person who promoted the bot (`my_chat_member.from`) is an admin of this bot. Otherwise the bot leaves the chat and records nothing.
- M4 Losing admin (or the invite right) marks the channel «از دسترس خارج» at once, answers become `unknown`, and the owner gets ONE message per loss with how to fix it. Recovery also says so once.
- M5 A peer may ask only about channels this bot is in. Any other chat → `unknown`, with no Telegram call.
- M6 Cache: member 10 min, absent 30 s, unknown not cached; `chat_member` / `chat_join_request` events update it at once. Same (chat,user) in flight → one call. 20 Telegram calls/s; on 429 pause for retry_after and answer `unknown`.
- M7 A bot without a valid key gets no answer at all (no error that reveals anything).
- M8 Daily counts per channel: joined, left, requested; and joined per invite-link name. Kept 400 days.
- M9 Only admins of this bot get replies in private; anyone else gets one polite line. It never speaks in channels.
- M10 Nothing is deleted from the customer's channels, and join requests are never approved or declined by the bot.

## 3. Talking between a customer's bots: `platform-contracts/link/v1` + `products/kit/link`
Every product container shares ONE bus identity, so the bus cannot tell bots apart: every message carries an HMAC under a pairing key only the two bots hold.
- `linkv1.Address(instanceID)` = 26 chars, lower base32 (no padding) of the first 16 bytes of SHA-256("platform.link/v1\x00"+instanceID). Public, not secret, survives a token swap.
- Subject `svc.v1.link.<address>.<op-with-dots-as-dashes>`, queue `link`. Role `product`: publish `svc.v1.link.*.*`, subscribe `svc.v1.link.*.* link` only (queued), allow responses.
- Request `{v:1, from, to, key_id, nonce(16B), at(unix ms), op, username, body, mac}`; reply `{v:1, nonce, at, ok, code, username, body, mac}`. MAC = HMAC-SHA256, domain-separated (`platform.link/v1/req`, `/rep`), every field length-prefixed, body = exact bytes. A reply's MAC covers the request nonce. Skew ±2 min, body ≤ 64 KB. All v1 ops are reads or idempotent by an id in the body, so there is no replay store.
- `username` is the sender's current @username; after a verified message the other side updates its stored name, so replacing a bot never leaves links pointing at the old one.
- Ops: `member.check {chat_id,user_id}` → `{state, pass, checked_at}`; `member.channels {}` → `{channels:[{chat_id,title,username,url,accepts_requests,ok}]}`. Client timeout 1.5 s.
- Pairing is done by the OWNER'S BROWSER, as guardian does today: provider makes the key (`POST /api/links`), browser writes it to the consumer (`PUT /api/links/{address}`), then confirms (`POST /api/links/{address}/connected`). Also `GET /api/links/self`, `GET /api/links`, `POST …/rotate` (the old key stays valid until the consumer confirms the new one), `DELETE`. Keys are sealed with secretbox, returned exactly once, never logged. Needs the bot's settings permission.

## 4. Using it: `products/kit/membership` (uploader and guardian share it)
`Resolver.Check(ctx, chat, user)` → In | Out | Unknown:
1. the paired ممبر covers this chat → ask it; `pass` → In, `absent` → Out;
2. no pairing, or its answer is `unknown`/timeout → the bot's own getChatMember; `restricted` counts as in only with `is_member`;
3. that fails too → Unknown («الان نمی‌توانم بررسی کنم»).
Coverage (which chats the ممبر has) is refreshed every 5 min and kept in Redis 24 h. Circuit breaker: after 3 timeouts in a row skip the ممبر for 30 s, so a dead ممبر never slows file delivery.
Lock pages: the channel picker lists the ممبر's channels («از ممبر»); saving a lock verifies that someone (ممبر or the bot itself) can check that chat; otherwise refuse with the reason. This also closes audit defect 4 (locks saved without checking).

## 5. Bot screens (Persian, compact, rules/22-bot-ux.md)
Home: counts, health line, «➕ افزودن به کانال» (t.me/<bot>?startchannel&admin=invite_users), «📡 کانال‌ها», «🤖 ربات‌های وصل», «📊 آمار», «⚙️ پنل وب». Channel page: state, accepts requests on/off, today's numbers, refresh. Connecting bots is done in the web panel (button opens it).

## 6. Web panel (same shell and look as guardian; route list: داشبورد، کانال‌ها، ربات‌های وصل، آمار، ادمین‌ها، تنظیمات)
Dashboard: channels ok/lost, connected bots, today's joins, 30-day joined/left chart, attention list. Channels: rows with state, request switch, invite link, «بررسی دوباره». Bots: the customer's own bots from the hub with «وصل کن» / «قطع کن», last seen, errors in plain words. Numbers real only.

## 7. Runtime
Product slug `member`, title «ربات ممبر». Own database `member` (RLS like guardian, `member_app` role, env `MEMBER_POSTGRES_DSN`, `MEMBER_ENCRYPTION_KEY`), migrations from 0001, `memberd`, 48 MB soft memory limit. NATS is REQUIRED for it to be useful: without it the bot runs, says so in status and the panel, and answers nothing.
