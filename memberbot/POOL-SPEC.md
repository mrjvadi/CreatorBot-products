# Member-bot pool + campaign readiness (owner request 2026-12-18)

Owner (verbatim): «توی پروژه قسمت تبلیغات الان نمیتونه عضویت رو بگیره چون ربات ممبر اصلی داخل اون کانال نیست این رو باید بررسی کنی و اگه نبود داخل تبلیغات نیاد و به کسی که تبلیغات رو سفارش داده ایدی چندتا ربات ممبر که کمترین فشار رو داره بفرسته که داخل کانالش اضافه کنه»

Binding: rules/25-code-quality.md. Platform ads = `ads/` (adsd + adsbot), memberbot = `memberbot/`, contract `platform-contracts/member/v1`.

## 1. memberbot pool
- memberbotd runs N bot tokens (env `MEMBERBOT_TOKENS` comma list, or `MEMBERBOT_TOKENS_FILE`; old `BOT_TOKEN` still works as a pool of one). One poller + one membercheck.Checker per token; all share one process.
- Per bot it knows: @username, chats where it is admin with `can_invite_users` (from my_chat_member + error learning, already in membercheck standing), checks in the last hour (load).
- `svc.v1.member.check` is answered by the bot that is admin in that chat (any of them; prefer least loaded); none → `unverifiable` as today.
- New query `svc.v1.member.standing {chat_id}` → `{bots:[{username, admin, can_invite}], covered bool}` (covered = at least one pool bot is admin with invite right).
- New query `svc.v1.member.suggest {n ≤5}` → `{bots:[{username, chats, checks_per_hour, add_url}]}` sorted by load (chats weighted + recent checks), `add_url` = `https://t.me/<bot>?startchannel&admin=invite_users`.
- Optional event `evt.v1.member.standing.changed {chat_id, covered}` published when a pool bot gains/loses admin in a chat (so ads reacts at once).
- Roles: ads publishes the two queries and subscribes the event; memberbot serves/publishes them.
- Status for operators: `svc.v1.member.admin.pool` (panel) → per bot username, chats, load, healthy. No tokens ever leave memberbotd.

## 2. ads readiness
- Campaign gets a readiness state from member standing: `needs_member_bot` when not covered. Such a campaign is never put in any slot (sponsor slots / plans), money is not spent, regardless of its approval state.
- Checked: at create/approve, on the standing event, and every 5 min for active campaigns (cache 1 min).
- Advertiser notice (adsbot, once per transition, and on every campaign view while not covered): «برای اینکه عضوگیری شمرده شود، یکی از این ربات‌ها را در کانالتان ادمین کنید (فقط دسترسی دعوت کاربران):» + 3 least-loaded bots as URL buttons (add_url) + «بررسی دوباره» button. When covered → «کمپین فعال شد» once.
- Customer panel «تبلیغات» page and operator ads campaigns page show the state and the same list.
## 3. Panel operator
Small «ربات‌های ممبر» card on the operator ads page: pool bots with chats/load/health (from admin.pool).
