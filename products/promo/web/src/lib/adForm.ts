// The ad editor's form state and its conversion to and from the API. Pure.
import { fromLocalInput, toLocalInput } from '@kit/lib'
import type { Ad, AdInput, Style, TargetKind, Window } from '../api'
import { ALL_DAYS, formatTime, parseTime } from './schedule'

export const MAX_LABEL = 64
export const MAX_TITLE = 128
export const MAX_WINDOWS = 7
export const MAX_PRIORITY = 100

export type WindowDraft = { days: number; from: string; to: string }

export type Form = {
  /** 0 for a link typed by hand. */
  chatId: number
  title: string
  url: string
  label: string
  style: Style
  mandatory: boolean
  targetKind: TargetKind
  tags: number[]
  bots: string[]
  timed: boolean
  windows: WindowDraft[]
  /** Local "YYYY-MM-DDTHH:mm", or "". */
  starts: string
  ends: string
  priority: string
  stopAfter: string
  stopViews: string
}

export const newWindow = (): WindowDraft => ({ days: ALL_DAYS, from: '08:00', to: '20:00' })

export const emptyForm = (): Form => ({
  chatId: 0, title: '', url: '', label: '', style: 'default', mandatory: false,
  targetKind: 'all', tags: [], bots: [], timed: false, windows: [], starts: '', ends: '', priority: '0', stopAfter: '', stopViews: '',
})

const msToLocal = (ms: number) => (ms > 0 ? toLocalInput(new Date(ms).toISOString()) : '')
const localToMs = (v: string) => {
  const iso = fromLocalInput(v)
  return iso ? Date.parse(iso) : 0
}

export function formFromAd(ad: Ad): Form {
  return {
    chatId: ad.chat_id, title: ad.title, url: ad.url, label: ad.label, style: ad.style, mandatory: ad.mandatory,
    targetKind: ad.target.kind, tags: ad.target.tags, bots: ad.target.bots,
    timed: ad.windows.length > 0,
    windows: ad.windows.map((w) => ({ days: w.days, from: formatTime(w.from), to: formatTime(w.to) })),
    starts: msToLocal(ad.starts_at), ends: msToLocal(ad.ends_at),
    priority: String(ad.priority), stopAfter: ad.stop_after_joins > 0 ? String(ad.stop_after_joins) : '',
    stopViews: ad.stop_after_views > 0 ? String(ad.stop_after_views) : '',
  }
}

/** The windows a draft means; a half-typed time is left out. */
export function windowsOf(f: Pick<Form, 'timed' | 'windows'>): Window[] {
  if (!f.timed) return []
  const out: Window[] = []
  for (const w of f.windows) {
    const from = parseTime(w.from), to = parseTime(w.to)
    if (from !== null && to !== null && w.days !== 0) out.push({ days: w.days, from, to })
  }
  return out
}

export function toInput(f: Form, version: number): AdInput {
  return {
    chat_id: f.chatId, title: f.title.trim(), url: f.url.trim(), label: f.label.trim(), style: f.style, mandatory: f.mandatory,
    target: { kind: f.targetKind, tags: f.targetKind === 'tags' ? f.tags : [], bots: f.targetKind === 'bots' ? f.bots : [] },
    windows: windowsOf(f), starts_at: localToMs(f.starts), ends_at: localToMs(f.ends),
    priority: Math.min(MAX_PRIORITY, Math.max(0, Math.trunc(Number(f.priority)) || 0)),
    stop_after_joins: Math.max(0, Math.trunc(Number(f.stopAfter)) || 0),
    stop_after_views: Math.max(0, Math.trunc(Number(f.stopViews)) || 0), version,
  }
}

/** Field → English sentence. The same field names the server uses, so both can fill one error map. */
export type Problems = Partial<Record<string, string>>

const TG_LINK = /^https:\/\/t\.me\/\S+$/

/** What can be said before asking the server. */
export function problemsOf(f: Form): Problems {
  const p: Problems = {}
  if (f.title.trim() === '') p.title = 'Give the channel a name'
  if (!TG_LINK.test(f.url.trim())) p.url = 'The link must start with https://t.me/'
  if (f.mandatory && f.chatId === 0) p.mandatory = 'A mandatory button needs a channel to check'
  if (f.targetKind === 'tags' && f.tags.length === 0) p.target = 'Choose at least one tag'
  if (f.targetKind === 'bots' && f.bots.length === 0) p.target = 'Choose at least one bot'
  if (f.timed && windowsOf(f).length !== f.windows.length) p.windows = 'Each window needs days and two times'
  if (f.timed && f.windows.length === 0) p.windows = 'Add at least one window, or choose “Always”'
  const a = localToMs(f.starts), b = localToMs(f.ends)
  if (a > 0 && b > 0 && b <= a) p.dates = 'The end must be after the start'
  return p
}

/** The link a public channel has, for a channel the ممبر did not give one for. */
export function linkOfChannel(c: { url: string; username: string }): string {
  if (c.url) return c.url
  return c.username ? `https://t.me/${c.username}` : ''
}
