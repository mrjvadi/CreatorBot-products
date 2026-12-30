// The banner side of the promo panel's API. Shapes mirror internal/web (Go).
import type { TextEntity } from '@kit/bottext/rich/entities'
import { call, type Window } from './api'

export type ButtonColour = '' | 'primary' | 'success' | 'danger'
export type LinkButton = { text: string; url: string; style?: ButtonColour; icon_custom_emoji_id?: string }
export type ButtonRows = LinkButton[][]

export type PostButtons = { enabled: boolean; rows: ButtonRows }
/** A channel the bot is (or was) admin in; `missing` holds the rights it lacks, `reason` why it was lost. */
export type Chat = {
  chat_id: number
  title: string
  username: string
  ok: boolean
  reason: string
  missing: string[]
  member_count: number
  tags: number[]
  rights: { post: boolean; edit: boolean; delete: boolean }
  post_buttons: PostButtons
}
/** parent_id 0 is a root. */
export type ChatTag = { id: number; name: string; parent_id: number }

export type Reply = { message_id: number; minutes: number }
/** How the replies are shown: one after another, or the whole set posted again every period. */
export type ReplyMode = 'sequential' | 'repeat'
export type Banner = {
  id: number
  name: string
  keep_as_last: boolean
  pin: boolean
  delete_previous: boolean
  buttons: ButtonRows
  replies: Reply[]
  version: number
  created_at: number
  /** The banner stays until the end of its cycle; otherwise `lifetime_minutes` says how long. */
  stay_full_cycle: boolean
  lifetime_minutes: number
  reply_mode: ReplyMode
  repeat_every_minutes: number
  /** Each repeat of the replies is deleted this long after it was posted; 0 keeps it until the next repeat. */
  repeat_delete_minutes: number
  premium: boolean
  /** The post the bot copies has custom emoji, so «متن پرمیوم» has something to keep. */
  has_custom_emoji: boolean
  /** Absent for a post the bot has no record of. */
  content?: BannerContent
}
export type MediaKind = 'photo' | 'video' | 'animation' | 'document'
export type BannerContent = { text: string; entities: TextEntity[]; media_kind: '' | MediaKind }
/** What the composer sends beside the file. */
export type Compose = {
  name: string
  text: string
  entities: TextEntity[]
  buttons: ButtonRows
  premium: boolean
  kind: '' | MediaKind
  version?: number
  keep_file?: boolean
}
export type BannerInput = Pick<
  Banner,
  'name' | 'keep_as_last' | 'pin' | 'delete_previous' | 'buttons' | 'replies' | 'version' | 'stay_full_cycle' | 'lifetime_minutes' | 'reply_mode' | 'repeat_every_minutes' | 'repeat_delete_minutes' | 'premium'
>

/** What the last premium test found; `checked` is false when none ever ran. */
export type Premium = { checked: boolean; capable: boolean; chat_id: number; checked_at: number }

export type CampaignState = 'draft' | 'running' | 'paused' | 'ended'
export type CampaignAction = 'pause' | 'resume' | 'end'
export type Order = 'rotate' | 'random'
export type Campaign = {
  id: number
  name: string
  windows: Window[]
  interval_minutes: number
  order: Order
  rotation_minutes: number
  delete_after_minutes: number
  /** Unix ms, 0 for none. */
  end_at: number
  /** Unix ms, 0 for at once. */
  start_at: number
  /** 0 for no limit. */
  max_sends: number
  min_member_count: number
  state: CampaignState
  ended_reason: '' | 'date' | 'manual' | 'count'
  banners: number[]
  tags: number[]
  chats: number[]
  version: number
  /** Why the planner does not plan this running campaign (its repeats would use too much of Telegram's rate); absent when it does. */
  refusal?: string
}
export type CampaignInput = Omit<Campaign, 'id' | 'state' | 'ended_reason' | 'refusal'>

/** Server states; `uncertain` is a send whose outcome Telegram never confirmed. */
export type SlotState = 'planned' | 'projected' | 'live' | 'done' | 'cut' | 'uncertain' | 'failed'
export type TimelineEntry = {
  at: number
  end: number
  state: SlotState | string
  campaign: { id: number; name: string }
  banner: { id: number; name: string }
  channel: { chat_id: number; title: string }
}
export type Timeline = { day: string; items: TimelineEntry[] }

export type BannerTemplate = { keep_as_last: boolean; pin: boolean; delete_previous: boolean; buttons: ButtonRows; reply_minutes: number[] }
export type CampaignTemplate = Pick<Campaign, 'windows' | 'interval_minutes' | 'order' | 'rotation_minutes' | 'delete_after_minutes' | 'min_member_count'>
export type Template =
  | { id: number; kind: 'banner'; name: string; data: BannerTemplate }
  | { id: number; kind: 'campaign'; name: string; data: CampaignTemplate }

export type TimelineFilter = { day: string; campaign: number; channel: number }

const items = <T>(r: { items: T[] }) => r.items ?? []

// The server sends [] for an empty list; these keep a null or a missing field
// from reaching a component that calls .length or .map on it.
const chat = (c: Chat): Chat => ({ ...c, missing: c.missing ?? [], tags: c.tags ?? [], post_buttons: { ...c.post_buttons, rows: c.post_buttons?.rows ?? [] } })
const banner = (b: Banner): Banner => ({
  ...b,
  buttons: b.buttons ?? [],
  replies: b.replies ?? [],
  content: b.content && { ...b.content, entities: b.content.entities ?? [] },
})

function form(input: Compose, file: File | null): FormData {
  const out = new FormData()
  out.set('banner', JSON.stringify(input))
  if (file) out.set('file', file)
  return out
}
const campaign = (c: Campaign): Campaign => ({ ...c, windows: c.windows ?? [], banners: c.banners ?? [], tags: c.tags ?? [], chats: c.chats ?? [] })

export const bannerApi = {
  chats: () => call<{ items: Chat[] }>('GET', 'api/chats').then(items).then((l) => l.map(chat)),
  recheck: (id: number) => call<{ chat: Chat }>('POST', `api/chats/${id}/recheck`, {}).then((r) => chat(r.chat)),
  setChatTags: (id: number, tags: number[]) => call<{ chat: Chat }>('PUT', `api/chats/${id}/tags`, { tags }).then((r) => chat(r.chat)),
  setPostButtons: (id: number, p: PostButtons) => call<{ chat: Chat }>('PUT', `api/chats/${id}/post-buttons`, p).then((r) => chat(r.chat)),

  chatTags: () => call<{ items: ChatTag[] }>('GET', 'api/chat-tags').then(items),
  createChatTag: (name: string, parent: number) => call<{ tag: ChatTag }>('POST', 'api/chat-tags', { name, parent_id: parent }).then((r) => r.tag),
  updateChatTag: (id: number, name: string, parent: number) => call<{ tag: ChatTag }>('PATCH', `api/chat-tags/${id}`, { name, parent_id: parent }).then((r) => r.tag),
  deleteChatTag: (id: number) => call<{ ok: boolean }>('DELETE', `api/chat-tags/${id}`),

  banners: () => call<{ items: Banner[] }>('GET', 'api/banners').then(items).then((l) => l.map(banner)),
  banner: (id: number) => call<{ banner: Banner }>('GET', `api/banners/${id}`).then((r) => banner(r.banner)),
  updateBanner: (id: number, input: BannerInput) => call<{ banner: Banner }>('PUT', `api/banners/${id}`, input).then((r) => banner(r.banner)),
  composeBanner: (input: Compose, file: File | null) => call<{ banner: Banner }>('POST', 'api/banners/compose', form(input, file)).then((r) => banner(r.banner)),
  composeContent: (id: number, input: Compose, file: File | null) =>
    call<{ banner: Banner }>('PUT', `api/banners/${id}/content`, form(input, file)).then((r) => banner(r.banner)),
  deleteBanner: (id: number) => call<{ ok: boolean }>('DELETE', `api/banners/${id}`),

  premium: () => call<{ premium: Premium }>('GET', 'api/premium').then((r) => r.premium),
  checkPremium: (chat: number) => call<{ premium: Premium; left: boolean }>('POST', 'api/premium/check', { chat_id: chat }),

  campaigns: () => call<{ items: Campaign[] }>('GET', 'api/campaigns').then(items).then((l) => l.map(campaign)),
  campaign: (id: number) => call<{ campaign: Campaign }>('GET', `api/campaigns/${id}`).then((r) => campaign(r.campaign)),
  createCampaign: (input: CampaignInput) => call<{ campaign: Campaign }>('POST', 'api/campaigns', input).then((r) => campaign(r.campaign)),
  updateCampaign: (id: number, input: CampaignInput) => call<{ campaign: Campaign }>('PUT', `api/campaigns/${id}`, input).then((r) => campaign(r.campaign)),
  deleteCampaign: (id: number) => call<{ ok: boolean }>('DELETE', `api/campaigns/${id}`),
  changeCampaign: (id: number, version: number, action: CampaignAction) =>
    call<{ campaign: Campaign }>('POST', `api/campaigns/${id}/${action}`, { version }).then((r) => campaign(r.campaign)),

  timeline: (f: TimelineFilter) => {
    const q = new URLSearchParams({ day: f.day })
    if (f.campaign > 0) q.set('campaign', String(f.campaign))
    if (f.channel !== 0) q.set('channel', String(f.channel))
    return call<Timeline>('GET', `api/timeline?${q}`).then((r) => ({ ...r, items: r.items ?? [] }))
  },

  templates: () => call<{ items: Template[] }>('GET', 'api/templates').then(items),
  createTemplate: (kind: Template['kind'], name: string, data: BannerTemplate | CampaignTemplate) =>
    call<{ template: Template }>('POST', 'api/templates', { kind, name, data }).then((r) => r.template),
  deleteTemplate: (id: number) => call<{ ok: boolean }>('DELETE', `api/templates/${id}`),
}

