# Poster helpers: security and behaviour

Spec of part B (and the backend of D) of `platformbots/SPEC-TOKENS-HELPER-EMOJI.md`. Contract:
`platform-contracts/poster/v1`. Code: `internal/poster`.

## Roles
A pool bot is `member` (today's behaviour), `poster`, or both. A bot without a row is `member` only, so nothing
changes until the operator adds the poster role. A poster-only bot is not asked about members, not suggested to
advertisers, not counted as coverage and does not serve publisher channels. The roles of a bot configured in the
environment cannot be changed (like removal). Use a separate bot for posting: a bot with both roles also registers
the channels it is added to as publisher channels of ads.

## Who is asking (products share one NATS role)
Products cannot be told apart on the bus, so a claimed instance id proves nothing.
- Enrolment: the product forwards the `X-Panel-Identity` token the panel signed for a request of this instance.
  The service verifies it with the platform public key (`MEMBERBOT_PLATFORM_KEY`), checks that creator knows the
  instance and it is running, and issues a random key. Only its hash is stored; a new enrolment replaces it.
  Without the public key nothing can enrol and the feature stays invisible.
- Every other request carries `{instance, key}`. A wrong key is `poster_bad_key`.

## Who the owner is
Always asked of creator (`svc.v1.creator.instance`), never taken from the product.

## Where a customer may post
For every post, edit and pin the helper asks Telegram `getChatMember` twice:
- the owner: `creator`, or `administrator` (in a channel also with the right to post);
- the helper itself: in a channel an administrator that may post; in a group a member.
So a customer posts only into chats he administers. A chat he does not administer is `poster_owner_not_admin`.

## Own posts only
Every post is recorded with its instance. Edit, delete and pin take only a recorded post of the same instance.
Deleting one's own post stays possible after the owner lost admin (it removes content only).

## Send to me
The recipient is the person in a fresh panel identity token for this instance, never an id given by the product.
If they have not pressed Start on the helper the answer is `t.me/<helper>?start=<code>`: 192 random bits, stored
hashed, 15 minutes, one use, bound to that person and that instance. Another person opening it is told only that
the link does not work.

## Files
A file travels in chunks over NATS (at most 20 MB, four kinds), named by its SHA-256, checked against it when
complete, bound to the sending instance, held in memory for 20 minutes within a fixed total. The service never
fetches a URL, so there is no request forgery. A Telegram `file_id` of another bot is never accepted.
(This replaces "a signed URL" of the platform spec with something that has no URL at all.)

## Repeats, limits, 429
- `request_id` is unique per instance. A repeat gets the first answer. A request that died between Telegram and
  the record is `poster_uncertain` and is never posted again.
- Per instance and per bot token buckets; Telegram's 429 pauses that bot for `retry_after`; both answer
  `resource_exhausted` with `retry_after_s`.

## Custom emoji capability
Four facts per bot, each `yes`, `no` or `unknown`: text entities and button icons, each for groups (private chats
follow the group rule) and for channels. Telegram reports no error; it drops either one silently, so both the
returned entities and the returned `reply_markup` are compared. Nothing is inferred from the username: a
non-`bot` username does not prove channel capability (tried 2026-12-27: a Premium owner's bot with a free second
username kept 3 of 3 in a private chat and 0 of 3, with the icon dropped, in a channel). Groups were not tried.
Learned from: the welcome message after Start, the operator's "check again" (a test message to the operator, and to
a channel the operator administers, deleted at once), and every real post. A customer's chat never gets a test
message.

## Platform switch
`poster` switch, stored in memberbot's database. The feature is available only with the switch on, a database, the
platform key and at least one healthy poster bot; otherwise `status` says unavailable and products show nothing.

## One replica
Files and rate limits are in memory, and Start arrives through long polling: the poster subjects are served only
with `POLL_UPDATES=true`.
