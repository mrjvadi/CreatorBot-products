# ربات تبلیغات (`products/promo`) — spec, owner approved the design 2026-12-11

Binding: `rules/25-code-quality.md`. Owner's words and design page: `design-review/member-ads/`. The earlier bot it continues: `admanager-bot` in CreatorBotV3 git history (`git show '60863c1~1:admanager-bot/FEATURES_V2.md'` and its models) — every feature there that worked must work here (list in §5). The platform's own adsbot (TON marketplace) is a different product and is not touched.

## 1. What it is
The customer's own ad manager. Their uploader/guardian bots and their ممبر pair with it (kit/link, promo is the PROVIDER). Two jobs:
- **A. Join buttons on bots** (phase P1): a «عضویت در کانال» button is an ad; it is placed on all bots, on bots with a tag, or on chosen bots, at chosen hours/days/dates.
- **B. Banners in channels** (phase P2): the promo bot itself is admin in the customer's channels and posts banners on a schedule (admanager features), plus link buttons under its banners and under other posts of chosen channels.

## 2. P1 — join buttons
Entities (all tenant-isolated, RLS like guardian):
- bots: paired consumers (from bot_links) + tags (many-to-many, tag names 1–32 chars).
- button ad: `channel` (chat_id, title, url — picked from the ممبر's channels or typed), label (default «عضویت در <title>»), style (default/primary/success), mode mandatory|optional, targets all | tags[] | bots[], schedule: day-of-week mask + daily window from–to minutes in Asia/Tehran (to < from = crosses midnight; several windows allowed), optional starts_at/ends_at, priority, stop_after_joins (0 = none), state draft|active|paused|ended (ended reason: date, joins, manual).
- Rules (each a test):
  - B1 The schedule is a pure package `products/kit/schedule` (windows, midnight crossing, DST-free Tehran offset via time.LoadLocation with an embedded tzdata fallback, next-change time). Consumers and promo use the same code.
  - B2 Delivery is a PLAN the consumer pulls: op `promo.plan {rev}` every 60 s (and at start). Reply `{rev, valid_until, buttons:[{id, chat_id, title, url, style, mandatory, priority, windows, starts_at, ends_at}]}` already resolved for THAT consumer (tags/bots applied). Unchanged rev → `{rev}` only. Consumer keeps the last plan in its DB (survives restarts) and evaluates locally each time; promo being down changes nothing until `valid_until` (7 days after the last successful pull), after which the plan is dropped. Disconnecting deletes the plan at once.
  - B3 On the consumer, active ad buttons are shown after the bot's own locks; at most 5 (setting 0–10) per bot, by priority then id; a mandatory ad chat is checked with the membership resolver like any lock (unknown → «بعداً»), optional ones are only shown. Platform sponsored slots are unaffected and come first.
  - B4 Attribution: when the channel is covered by a paired ممبر, promo asks it for a named invite link per (ad, bot) — new op `member.invite {chat_id, name}` (name `p<ad>b<bot>`, idempotent: same name → same link; uses createChatInviteLink name; ممبر needs invite right). The plan carries that URL. Without a ممبر the plain URL is used and joins are not counted per bot.
  - B5 Counting: promo reads joins per link name from the ممبر (new op `member.stats {names[], from_day}` → per name per day joined/left), every 5 min; `stop_after_joins` ends the ad when reached (once, with a notice to the owner).
  - B6 Ending/pausing takes effect at the next plan pull (≤60 s); the panel says so.
  - B7 Two admins editing the same ad: optimistic `version`; the second save gets «این تبلیغ همین الان تغییر کرد».
- Panel (webkit): داشبورد (active now, next changes, joins today/7d), دکمه‌ها (list with state chips and «الان روی ۳ ربات فعال است»), new/edit form with live preview of the bot keyboard and a 24-hour timeline like the design page, ربات‌ها و تگ‌ها (pair from the customer's bot list — provider flow, tag chips), آمار (per ad, per bot, per day), ادمین‌ها, تنظیمات (max buttons per bot, timezone fixed to Tehran shown).
- Bot (Telegram, admins only, compact Persian): home with counts, «➕ دکمهٔ تازه» short wizard (channel → mode → where → when), list with pause/resume/end, «📊 آمار», «⚙️ پنل وب». Anything complex → panel link.

## 3. P2 — banners (later phase; design here so P1 leaves room)
Channels the promo bot is admin in (registered like ممبر M3), channel tags, banners (copied source messages + sequential replies each with its own duration), campaigns (daily window incl. midnight, interval, rotation or random order, delete-after, keep-as-last-message, pin, delete-previous-on-repost, min member count, targets tags/channels, end date), reminder N minutes before, day timeline with prev/next day, templates, link buttons under banners, and «دکمه زیر پست‌های کانال»: on channel_post the bot adds the channel's configured buttons with editMessageReplyMarkup when the post has none. Jobs in Postgres with `FOR UPDATE SKIP LOCKED`, lease + retry, idempotent by (reservation, step). Rights needed: post, edit, delete, pin; missing ones are shown per channel.

## 4. Runtime
Slug `promo`, title «ربات تبلیغات», binary `promod`, DB `promo` (role promo_app, `PROMO_POSTGRES_DSN`, `PROMO_ENCRYPTION_KEY`), NATS required. 48 MB memory limit.

## 5. admanager parity checklist (P2 must tick all)
channels + tags (tree) · any content without "forwarded from" · daily window start–end incl. midnight, cut the running cycle at window end · interval · rotation · delete after · sequential replies with own durations · three ways to add content (reply to existing ad / new ad / simple post) · keep-as-last + pin + delete-previous per ad · full edit of ads · reminder before each send · timeline (today, prev/next day, filters) · templates · stats. Known gaps of the old bot to do right: clicks/views were never counted (P1 counts joins; views of channel posts can be read with getChat? no — leave views out and say so), settings were half done.
