// The platformbots API client. Shapes mirror platformbots/internal/service.
import { createApi } from '@kit/api'
import type { Draft, Post, Source } from '@kit/broadcast'

const CODES: Record<string, string> = {
  invalid: 'The value is not valid',
  internal: 'Something went wrong',
  link_required: 'A join link is needed',
  bad_link: 'Use an invite link: https://t.me/+…',
  other_chat: 'Use an invite link: https://t.me/+…',
  no_chat: 'No pool bot is an admin of this channel, or the number is wrong',
  not_declared: 'The bot has not sent its buttons yet. Start or update it, then try again.',
  conflict: 'This channel is already in the list',
  not_found: 'Nothing found',
  'broadcasts are switched off': 'broadcasts are switched off',
  'this broadcast is not running': 'this broadcast is not running',
  'this broadcast is not paused': 'this broadcast is not paused',
  'could not queue the broadcast': 'could not queue the broadcast',
  'could not load broadcasts': 'could not load broadcasts',
  'could not cancel': 'could not cancel',
  test_first: 'First press “Preview to me” and wait until it reaches you; then send this same message.',
  bad_message: 'Write up to 4000 characters; a button needs a title and an https:// or tg:// link.',
}

export const { call } = createApi({ codes: CODES })

export type Perms = Record<never, boolean>
export type Me = { telegram_id: number; owner: boolean; perms: Perms; instance: string; bot_username: string; bot: 'creator' | 'wallet' | 'ads' }
export type Overview = { bot: string; active: boolean; switched_off: number; counts: { users: number; active_30d: number; new_7d: number; history: number; reachable: number; reachable_all: number; blocked: number } }
export type User = { id: number; first_seen: string | null; last_seen: string | null; from_history: boolean; blocked: boolean }
export type JoinInfo = { counts: { lock_id: number; viewers: number; members: number }[]; pool: { username: string; add_url: string }[] }

/** The server's page size for the user list. */
export const PAGE = 50

export const api = {
  me: () => call<Me>('GET', 'api/me'),
  join: () => call<JoinInfo>('GET', 'api/join'),
  overview: () => call<Overview>('GET', 'api/overview'),
  users: (group: 'live' | 'history', q: string, offset: number) =>
    call<{ items: User[]; total: number }>('GET', `api/users?group=${group}&q=${encodeURIComponent(q)}&offset=${offset}`),
}

const message = (d: Draft) => ({ text: d.text, button_title: d.buttonTitle, button_url: d.buttonURL })

/** The bot's broadcasts as the shared page reads them; the bot itself sends. */
export const broadcasts: Source = {
  list: async () => {
    const [posts, { counts }] = await Promise.all([call<Post[]>('GET', 'api/broadcasts'), api.overview()])
    return {
      posts: posts.map((p) => ({ ...p, done: p.sent + p.failed + p.blocked + (p.unknown ?? 0) })),
      audiences: [
        { key: 'all', label: 'Started the bot', count: counts.reachable },
        { key: 'history', label: 'Everyone, with history', count: counts.reachable_all },
        { key: 'test', label: 'Test, only to me', count: 1, hidden: true },
      ],
    }
  },
  preview: (d) => call('POST', 'api/broadcasts', { ...message(d), audience: 'test' }),
  send: (d) => call('POST', 'api/broadcasts', { ...message(d), audience: d.audience, key: d.key }),
  previewDone: 'Queued; it will arrive in Telegram',
  cancel: (id) => call('POST', `api/broadcasts/${id}/cancel`),
  pause: (id) => call('POST', `api/broadcasts/${id}/pause`),
  resume: (id) => call('POST', `api/broadcasts/${id}/resume`),
}
