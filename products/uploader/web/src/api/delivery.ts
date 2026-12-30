// Delivery rendering (Lane B). Shapes mirror internal/web/delivery.go.

import { call } from './core'

export type DeliveryItem = {
  position: number
  kind: string
  caption: string
  /** The caption carries bold / links / spoilers captured at upload. */
  formatted: boolean
  caption_above: boolean
  can_caption_above: boolean
  can_cover: boolean
  cover: boolean
  stale: boolean
}

/** One Telegram request: a single message or an album, by item position. */
export type DeliveryPlanStep = { album: boolean; positions: number[] }

export type CodeDelivery = {
  protect: boolean
  /** 0 means no cap. */
  cap: number
  delivered: number
  items: DeliveryItem[]
  plan: DeliveryPlanStep[]
  /** The panel can start the cover conversation in the bot. */
  cover_via_bot: boolean
  preview_chats: number
}

export type CodeDeliveryUpdate = {
  protect?: boolean
  cap?: number
  items?: { position: number; caption_above?: boolean; clear_cover?: boolean }[]
}

export type PreviewResult = { chat_id: number; ok: boolean; error?: string }

export type DeliverySettings = {
  signature: string
  signature_on: boolean
  remove_links: boolean
  default_protect: boolean
  default_autodelete_seconds: number
  default_autodelete_min?: number
  warn_text: string
  warn_off: boolean
  warn_keep: boolean
}

export type DeliverySettingsView = DeliverySettings & {
  default_warn_text: string
  max_signature: number
  max_warn_text: number
}

export type PreviewChat = { chat_id: number; title: string }

const slug = (s: string) => encodeURIComponent(s)

export const deliveryApi = {
  code: (s: string) => call<CodeDelivery>('GET', `api/codes/${slug(s)}/delivery`),
  saveCode: (s: string, u: CodeDeliveryUpdate) => call<CodeDelivery>('PUT', `api/codes/${slug(s)}/delivery`, u),
  /** Ask the bot to wait for a cover photo from this admin; position null = every video. */
  requestCover: (s: string, position: number | null) => call<{ waiting: boolean }>('POST', `api/codes/${slug(s)}/delivery/cover`, position === null ? {} : { position }),
  sendPreview: (s: string) => call<PreviewResult[]>('POST', `api/codes/${slug(s)}/preview`),
  settings: () => call<DeliverySettingsView>('GET', 'api/settings/delivery'),
  saveSettings: (v: DeliverySettings) => call<DeliverySettingsView>('PUT', 'api/settings/delivery', v),
  previews: () => call<PreviewChat[]>('GET', 'api/previews'),
  addPreview: (chat_id: number, title: string) => call<PreviewChat[]>('POST', 'api/previews', { chat_id, title }),
  removePreview: (chat: number) => call<void>('DELETE', `api/previews/${chat}`),
}
