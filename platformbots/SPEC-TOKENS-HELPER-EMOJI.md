# Platform bot tokens, premium helper bots, emoji library, banner builder (owner, 2026-12-27)

Owner, in short: set the token of each platform bot himself; add member bots; publish premium banners for customers whose
own bot cannot, through a platform helper bot; build banners inside the ads bot's web view; search Telegram's premium
emoji and keep the ones an admin sends, to use in a banner, a button, anywhere; design the important panel pages well.

Binding: rules/25-code-quality.md, rules/22-bot-ux.md, products/kit/SPEC-SHARED-MODULES.md. Every feature has an on/off
switch with the coverage test. Migrations expand-only. No Persian in Go. Latin digits in bots. Tokens never logged, never
returned by any API, never in an event.

## What Telegram allows (core.telegram.org/bots/api, read 2026-12-27)
| Where | Custom emoji (text and `icon_custom_emoji_id` on buttons) |
|---|---|
| private chat, group, supergroup | bot whose OWNER ACCOUNT has Premium, in messages the bot itself sends |
| channel | only a bot with an extra username bought on Fragment |
| a message forwarded by a person without Premium | becomes the normal emoji |
Telegram gives no error: the entity is silently dropped. So capability is PROBED (promo/internal/premium does this for
channels) and kept per bot as two facts: `groups`, `channels`; each yes / no / not checked. Never promise more than the
probe found. A forward by a non-premium person is said plainly before he does it.

## A. Tokens of the platform's own bots (platformbots)
Bots: wallet, creator, ads, nil, monitor. Page «توکن ربات» in each bot's section, PLATFORM_ADMINS only, audited.
- Stored sealed (kit/secretbox, key `PLATFORMBOT_TOKEN_KEY`, held only by the services that need a token). Sent over NATS
  only as ciphertext, on a subject only that service's role may ask. The page shows @username, id, since when, by whom.
- Before saving: format, getMe, no webhook, not used by another platform bot or the member pool.
- Same bot (new token): switches at once. ANOTHER bot (other id): the page says what changes (people must press Start on
  the new bot, notices do not arrive before that, panel login goes through the new bot, links with the old @username) and
  asks to type the new @username.
- Services take the new token without a restart; one poller per token; the old poller stops first. The env token stays the
  fallback when nothing was saved or the service is unreachable. One tap goes back to the previous token.
- Every place that uses the token follows: creatord, paneld login, adsd, walletd notices, not only the bot process.

## B. Helper bots (memberbot pool)
The pool's bots get roles: `member` (today) and `poster`. Same token store, poller, panel page (choose roles when adding).
- Known per poster bot: chats where it may post, posts in the last hour (load), groups/channels capability (probe),
  who has pressed Start.
- Contract `platform-contracts/poster/v1`: suggest (least loaded, by wanted capability, with add_url asking only for
  post/edit/delete), standing of a chat, post, edit, delete, send to me.
- A customer may only post into a chat where HE is administrator (checked by the helper with getChatMember for the owner's
  Telegram id given by the platform, never by the product's word) and only his own posts can be edited or deleted.
- «Send me the banner»: if the person has started the helper, it sends; else the reply is a start link
  (`t.me/<helper>?start=<one-time code>`, 15 min, bound to that person) and the banner goes out right after Start.
- Limits per customer and per bot, 429 respected, idempotent by request id. Media travels as a short-lived signed file,
  never as a file_id (file ids do not cross bots). Report: message id, whether the custom emoji survived.
- Platform switch for the whole feature, off until the owner adds a poster bot.

## C. Emoji library (kit/emojilib + webkit/src/emoji)
- When an ADMIN sends the bot a message with custom emoji, they are kept (id, plain emoji, set name, kind static /
  animated / video), once each, and the bot says how many were saved. Switch `emoji_library`.
- Adding a whole set by its `t.me/addemoji/<name>` link (getStickerSet).
- Search of Telegram's own emoji: only a user account can (messages.searchEmojiStickerSets, messages.searchCustomEmoji,
  messages.getFeaturedEmojiStickers). A read-only tgagent call, answered through the platform with a cache of a day.
  The account and its permission are chosen by the owner in the panel; without it the search tab says so and the other
  two ways work.
- One picker component for all panels: saved / search / by link, real pictures (webp, webm; tgs drawn with lottie-web or
  its still picture), keyboard use, used in the text editor, the button editor and the banner builder. Files are served by the
  product after a check of kind and size, cached; the token never reaches a browser.
- Where the bot cannot send them, the picker says so at the place of use.

## D. Banner builder in promo's web view
- A banner is made from zero in the panel: text with formatting and emoji, picture/video, link buttons with colour and icon
  (webkit's keyboard editor), live Telegram preview. A banner sent to the bot keeps working as today.
- «پرمیوم» switch: if the customer's own bot is capable for the target, it posts. Else a helper is offered:
  «افزودن به کانال» / «افزودن به گروه» (least loaded, capable for that target), or «بنر را برایم بفرست».
- Campaign schedule, pin, last message, replies and reports work the same through a helper.

## E. Panels
Last: the important pages of each bot's web view (dashboard, the page used daily, creation forms) in the present design
system (rules + design-review), 390 and 1280, light and dark. No new visual language.
