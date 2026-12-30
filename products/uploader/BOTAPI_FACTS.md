# Bot API facts the parity lanes rely on

Verified on 2026-11-01 against the machine-readable spec of **Bot API 10.3 (August 24, 2026)**.
- Spec: https://github.com/PaulSonOfLars/telegram-bot-api-spec (`api.json`, generated from https://core.telegram.org/bots/api).
- core.telegram.org itself was unreachable from the dev machine.
- Anchors below follow the usual form `https://core.telegram.org/bots/api#<method-lowercase>`.

| Topic | Fact | Anchor |
|---|---|---|
| protect_content | Present on sendDocument, sendPhoto, sendVideo, sendAudio, sendMediaGroup, copyMessage, copyMessages, forwardMessage and forwardMessages | #senddocument, #copymessage |
| copyMessage | Returns **`MessageId` only**, not a Message. It accepts caption, parse_mode, caption_entities, show_caption_above_media, protect_content, reply_markup and video_start_timestamp. Paid-media, invoice and service messages can't be copied | #copymessage |
| copyMessages | 1–100 ids, **strictly increasing**. Missing ids are skipped. **Album grouping is kept.** Returns `[]MessageId`. It has `remove_caption` but no reply_markup | #copymessages |
| forwardMessages | 1–100 ids, strictly increasing | #forwardmessages |
| sendMediaGroup | **2–10 items**: photos, live photos, videos, documents or audios. Documents and audios group only with their own type. **No reply_markup.** Returns `[]Message` | #sendmediagroup |
| sendVideo cover | `cover` (file_id, URL or attach://) and `start_timestamp` exist | #sendvideo |
| show_caption_above_media | copyMessage, sendPhoto, sendLivePhoto, sendVideo, sendAnimation, sendPaidMedia and editMessageCaption. **Not** sendDocument or sendAudio | #sendphoto |
| Captions | 0–1024 chars after entities parsing; `parse_mode` or `caption_entities` | #senddocument, #formatting-options |
| Reactions | The `message_reaction` and `message_reaction_count` updates need the **bot to be an administrator in the chat** and must be listed **explicitly** in allowed_updates. Reactions set by bots are not delivered. setMessageReaction: a bot sets at most one reaction | #update, #setmessagereaction |
| chat_member | The bot must be an admin, and the update must be listed explicitly in allowed_updates | #update |
| allowed_updates | An empty list means everything **except** chat_member, message_reaction and message_reaction_count. If omitted, the previous setting is kept | #getupdates |
| createChatInviteLink | `name`, `expire_date`, `member_limit` (1–99999), `creates_join_request`. The bot must be an admin with the right permissions | #createchatinvitelink |
| getChatMember | Only *guaranteed* for other users when the bot is an admin of the chat | #getchatmember |
| ChatMemberRestricted | Has `is_member` (restricted but still in the chat, or not) | #chatmemberrestricted |
| 429 | `ResponseParameters.retry_after` (Integer seconds) and `migrate_to_chat_id` | #responseparameters |
| Stars | sendInvoice with `currency:"XTR"` and **`provider_token:""`**; refunds via `refundStarPayment(user_id, telegram_payment_charge_id)`. Updates: `pre_checkout_query`, plus `successful_payment` on the message | #sendinvoice, #refundstarpayment |

Consequences for the plan:
- **"Must react" gate:** reactions arrive only where the bot is admin. The spec does not say whether this covers private chats. Keep the gate out unless it is proven on a real bot.
- **Storage-channel delivery:** delivery uses `copyMessage`/`copyMessages`, which return only ids. Under a new token every delivery goes through copy. An album copied with copyMessages keeps its grouping but cannot carry reply_markup, so send the buttons in a separate message.
- **Albums:** albums with buttons need a follow-up message with the keyboard, because sendMediaGroup has no reply_markup.

## Bringing files in (import from a channel, grouping)

Verified on 2026-12-22 on https://core.telegram.org/bots/api (reachable this time; the spec names Bot API 10.5).

| Topic | Fact | Link |
|---|---|---|
| forwardMessage | "Service messages and messages with protected content can't be forwarded." Returns the sent `Message`, so the file of the original post can be read from it | https://core.telegram.org/bots/api#forwardmessage |
| Protected chats | `has_protected_content` is "True, if messages from the chat can't be forwarded to other chats" | https://core.telegram.org/bots/api#chatfullinfo |
| Forward origin | `forward_origin` of a channel post carries `date` (when originally sent), `chat` and `message_id`. `forward_from_chat` is no longer part of `Message` | https://core.telegram.org/bots/api#messageoriginchannel |
| forwardMessages / copyMessages | 1-100 strictly increasing ids, missing ones skipped, album grouping kept, but they return only `MessageId`, so they cannot be used to read posts | https://core.telegram.org/bots/api#forwardmessages |
| getChatMember | "only guaranteed to work for other users if the bot is an administrator in the chat" | https://core.telegram.org/bots/api#getchatmember |
| Send limits | About 1 message a second in one chat, at most 20 a minute in a group, about 30 a second for bulk sending. A figure for channels is not stated | https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this |

**Not verified:** whether a single forwarded member of an album keeps its `media_group_id`. The import therefore also treats posts of one kind, one id apart and posted in the same second, as one album.

