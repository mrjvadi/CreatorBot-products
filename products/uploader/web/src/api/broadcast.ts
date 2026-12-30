// Broadcasts. The routes are kit/broadcast's; the code picker is this bot's.

import type { Post } from '@kit/broadcast'
import { call } from './core'

export type Broadcast = Post

export type BroadcastOptions = {
  auto_delete_minutes: number
  pin: boolean
  button_title: string
  button_url: string
}

export type CodeOption = { slug: string; title: string; items: number; blocker: string }

export const broadcasts = {
  list: () => call<Broadcast[]>('GET', 'api/broadcasts'),
  sendText: (text: string, parseHTML: boolean, o: BroadcastOptions) =>
    call<Broadcast>('POST', 'api/broadcasts', { kind: 'text', text, parse_html: parseHTML, ...o }),
  sendCode: (code: string, o: Pick<BroadcastOptions, 'auto_delete_minutes' | 'pin'>) =>
    call<Broadcast>('POST', 'api/broadcasts', { kind: 'code', code, ...o }),
  draft: (kind: 'copy' | 'forward', o: BroadcastOptions) => call<Broadcast>('POST', 'api/broadcasts/draft', { kind, ...o }),
  confirm: (id: number) => call<Broadcast>('POST', `api/broadcasts/${id}/confirm`),
  cancel: (id: number) => call<Broadcast[]>('POST', `api/broadcasts/${id}/cancel`),
  pause: (id: number) => call<Broadcast>('POST', `api/broadcasts/${id}/pause`),
  resume: (id: number) => call<Broadcast>('POST', `api/broadcasts/${id}/resume`),
  deleteMessages: (id: number) => call<Broadcast>('POST', `api/broadcasts/${id}/delete-messages`),
  codes: (q: string) => call<CodeOption[]>('GET', `api/broadcasts/codes?q=${encodeURIComponent(q)}`),
}
