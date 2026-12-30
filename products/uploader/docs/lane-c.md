# Lane C: the lock library

Features: P-22, P-61, P-62, P-63, P-65, P-66, P-67, P-69, P-71, P-73, G-12 (PARITY.md section 1.4).
Owner decision D-06: instance-wide locks AND per-code locks, both kept.

## What it is

A lock library per instance (`instance_locks`, migration 0008). A library lock is a channel, a group
(`kind = chat`) or a plain link button (`kind = link`) the renter keeps independent of any code.
Per-code locks (`/lock`, the code editor) are unchanged. The two are merged when the bot decides.

| Field | Meaning |
|---|---|
| `mode` | `mandatory` blocks delivery until the user is a member. `optional` is shown as a button and never blocks. |
| `kind = link` | Telegram cannot say who followed a link, so a link is always optional and uncapped (a CHECK in the table). |
| `member_cap` | Switches the lock off after N joins. Joins are counted from the real `memberships` table since `cap_from` (the time the lock was added or its count was last reset), never from a counter. |
| `active`, `off_reason` | `off_reason = 'cap'` marks a lock that switched itself off. Switching it on again is refused (409 / `ErrCapReached`) until the cap is raised or the count reset. |

Sponsor and platform locks (`sponsor/v1`, `member/v1`) are untouched: the library only appends to
`Evidence.Sponsored` after the built-in collection has run.

## How the gate sees it

- `gate.Evidence.Optional` (new) lists optional chats. `gate.Verdict.Optional` returns the ones the user is not in.
  They never change the outcome (tests: `internal/gate/optional_test.go`).
- The evidence provider `locks` (`internal/bot/bot_locks.go`, Order 10) appends active mandatory chat locks to a copy
  of `Sponsored` (the gate checks them like the renter's chats), checks the user with `getChatMember` using the
  bot's token, records the answer in `memberships`, and enforces the member cap.
- If the library cannot be read the provider requires chat id 0, which nobody is in, so the user gets "try again"
  instead of the locks being skipped (fail closed).
- Optional buttons: appended above the "I joined" button of a join prompt (one line added in `redeem`), and sent
  as a short follow-up message after a delivery (`locks.optional`, a StageAfter step). Link locks are always shown.
- UP-04: inline search lists only ungated codes; while any mandatory library lock is on every code is gated, so
  inline search answers an empty list.

## Member cap: exactly once

`store.EnforceCap` is one `UPDATE ... WHERE active AND member_cap IS NOT NULL AND (count of joins since cap_from) >= member_cap`.
When many joins race to the cap, Postgres serialises on the row and the later updates find `active = false`; exactly
one call gets `RowsAffected() == 1`. Only that caller notifies the renter. Test:
`TestACapSwitchesTheLockOffExactlyOnceUnderConcurrentJoins` (40 goroutines, cap 10, exactly 1 winner).
The cap is checked on every redeem that passes through a capped lock, and on every `chat_member` join.

## Adding a lock

`@username`, a chat id, a public t.me link, or a forwarded channel post (bot only; PARITY marks it n/a for the panel).
Before saving, `internal/lockverify` resolves the chat (`getChat`) and calls `getChatMember(chat, bot)`; the bot must be
`administrator` or `creator`, otherwise the add is refused and nothing is saved. A private chat or user is refused.
The join link is the public `https://t.me/<username>`, or an invite link the bot creates when it is allowed to
(`createChatInviteLink`), or empty (the renter is told to give one). The bot and the panel use the same check.

## chat_member and my_chat_member

`internal/bot/chat_member.go` calls `RegisterUpdateHandler` with `Allowed: [chat_member, my_chat_member]`; that
registration is the only thing that puts them in `allowed_updates` (BOTAPI_FACTS: chat_member needs the bot to be an
admin and must be named explicitly). The handler:

- records every join and leave in a lock chat (library lock or a chat some code requires) through `remember`;
- on a join, clears the leave notice and enforces the cap;
- on a leave, sends the leave notice (see below);
- on `my_chat_member` where the bot loses admin rights in a lock chat, tells the admins who hold `settings`.

Leave notice: one message with the join button, only to a person the bot already knows (it cannot message others) who
has not blocked the bot and is not banned, once per 24 hours per person per chat (`lock_notifications`, claimed with
one `INSERT ... ON CONFLICT ... WHERE notified_at < now() - cooldown`), reset by a rejoin. Switch: setting
`locks.leave_notice` (`0` = off), `/gl notice on|off` or the panel.

## Bot commands (`/gl`, permission `settings`; anyone else sees "unknown command")

| Command | Does |
|---|---|
| `/gl ls` | list with mode, state, chat id, cap progress, and how many codes also require the chat |
| `/gl add <@username\|chat_id\|t.me link> [mandatory\|optional\|اجباری\|اختیاری] [cap=N]` | verify and add |
| `/gl add` | then forward a post from the channel, or send `@username` / the id |
| `/gl link <https link> <title>` | add a link button |
| `/gl rm <id>` | asks "yes/no" with buttons (`gl:y<id>`, `gl:n`) |
| `/gl on\|off <id>` | switch (on is refused while the cap is reached) |
| `/gl mode <id> mandatory\|optional` | change mode |
| `/gl cap <id> <N\|off>` | set or remove the cap |
| `/gl reset <id>` | restart the join count from now |
| `/gl title <id> <text>`, `/gl url <id> <link>` | edit the button |
| `/gl notice on\|off` | the leave notice |

## API routes (`internal/web/locks.go`; read: settings, codes or stats; change: settings)

| Route | Does |
|---|---|
| `GET /api/locks` | library, usage per chat, cap progress, stats from `memberships`, `leave_notice`, `can_check` |
| `POST /api/locks/check` `{ref}` | resolve a chat and check the bot is admin there (422 with a fixed sentence on failure) |
| `POST /api/locks` | add a chat lock (verified) or a link |
| `PATCH /api/locks/{id}` | `mode`, `title`, `url`, `member_cap` (0 clears), `active`, `reset_progress`; 409 when switching on a reached cap |
| `DELETE /api/locks/{id}` | remove; the `lock.<chat>` title/link setting is cleaned unless a code still requires the chat |
| `PUT /api/locks/settings` | `{leave_notice}` |

If the Messenger is not the real client (cannot do `getChat`/`getChatMember`/`getMe`) a chat lock is refused with 503
rather than saved unchecked; the page then shows a warning.

## Panel (`web/src/pages/locks/`, route `#/locks`, needs `settings`, sidebar "Lock library")

Page and states, for the design review:

1. Library, loaded: three tiles (mandatory now, optional now, new members); one card per lock with kind icon, title,
   mode / on / off / "cap reached" pills, the chat id in monospace LTR, cap progress bar (warn colour from 90%, green when
   reached), four real numbers (sent, joined, still inside, left), usage line, and the actions: switch, make optional /
   mandatory, edit, reset count, delete. Link locks have no numbers.
2. Loading skeleton. 3. Error with "Try again". 4. Empty state with an "Add a lock" button.
5. Add card: kind toggle (channel or group / link button); channel: reference field plus Check, then either an error
   notice (not admin, unknown, private) or a success notice with title, link, mode segmented control and cap; link:
   title and link. Warning when `can_check` is false.
6. Edit dialog (title, link, cap), Delete confirm, Reset-count confirm.
7. "When someone leaves" card with the leave-notice switch.
8. Code editor: a read-only "Library locks" card (slot `pages/codes/slots/locks.tsx`) listing active library locks with
   a link to the page; hidden when the admin may not read the library.

Strings are in `web/src/i18n/locks.ts`; API errors are fixed English sentences translated there.

## Migration 0008 and tests

`migrations/0008_locks.sql`: `instance_locks`, `lock_notifications`, both with `instance_id`, RLS forced, tenant policy,
grants. `migrations/isolation_test.d/0008_locks.sql` covers the CHECKs, the unique-per-chat index and cross-tenant
read, update, delete.

Go tests (new): `internal/lock` (parse, validate, cap math), `internal/lockverify` (admin / not admin / unknown /
private / invite link), `internal/gate/optional_test.go`, `internal/store/locks_test.go` (library, patch, cap exactly
once under concurrency, cap counts only joins since the lock was added, switch-on refusal, delete keeps a code's
setting, leave-notice claim, RLS), `internal/bot/locks_test.go` (mandatory library lock gates a lock-less code,
optional shown but never blocks, optional plus mandatory ordering, add by username / forward / refuse non-admin, stranger
gets nothing, mode/cap/on/off/rm confirm, cap notify once, leave notice once and switch-off, allowed_updates, bot loses
admin, list progress, inline search), `internal/web/locks_test.go` (routes, verification, permissions, cap conflict).

## Known limits

- Joins are counted with the application clock against `cap_from`, which the database sets; on a host with a
  skewed clock a join in the first moments could be missed or counted. Same machine in practice.
- A cap counts people first seen joining the chat since the lock was added. Joins that Telegram did not report (the
  bot not admin, no chat_member update and the person never asked for a file) are not seen.
- The title and join link live twice: on the library row and in the `lock.<chat>` setting that the join buttons read.
  Library edits write both. Editing the title of the same chat in the code editor writes only the setting.
- `chat_member` updates reach the bot only where it is an administrator.
- The forwarded-post flow reads `forward_from_chat`; if Telegram stops sending that legacy field the SDK needs to read
  `forward_origin`.
- Link locks and optional locks are shown as buttons only (no verification, by design).
