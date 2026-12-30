// Posting with the platform's helper bots. Shapes mirror internal/web/api_helper.go.
import { call } from './api'

export type Capability = 'yes' | 'no' | 'unknown'
export type EmojiResult = 'kept' | 'dropped' | 'none' | ''
export type Helper = { username: string; capability: Capability; icon_capability: Capability; posts_per_hour: number; add_url: string }
export type HelperChat = { chat_id: number; type: string; title: string; username?: string; helpers: string[] }
export type HelperState = { available: boolean; own_capable: boolean; helpers: Helper[]; group_helpers: Helper[]; chats: HelperChat[] }
export type Present = { username: string; can_post: boolean; capability: Capability; icon_capability: Capability }
export type Standing = { owner_admin: boolean; type?: string; helpers: Present[] }
export type Posted = { message_id: number; helper: string; emoji: EmojiResult }
export type Sent = { sent: boolean; helper: string; emoji?: EmojiResult; start_url?: string; expires_at?: string }
export type HelperPost = { chat_id: number; message_id: number; banner_id: number; helper: string; posted_at: number }

export const helperApi = {
  state: () =>
    call<HelperState>('GET', 'api/helper').then((s) => ({ ...s, helpers: s.helpers ?? [], group_helpers: s.group_helpers ?? [], chats: s.chats ?? [] })),
  check: (chat: number) => call<Standing>('POST', 'api/helper/check', { chat_id: chat }).then((s) => ({ ...s, helpers: s.helpers ?? [] })),
  sendMe: (banner: number, request: string) => call<Sent>('POST', `api/helper/banners/${banner}/send`, { request_id: request }),
  publish: (banner: number, request: string, chat: number) => call<Posted>('POST', `api/helper/banners/${banner}/publish`, { request_id: request, chat_id: chat }),
  posts: () => call<{ items: HelperPost[] }>('GET', 'api/helper/posts').then((r) => r.items ?? []),
  remove: (chat: number, message: number) => call<{ ok: boolean }>('DELETE', `api/helper/posts/${chat}/${message}`),
}

/** A new id for one press; a retry of the same press keeps it. */
export const requestId = () => Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('')
