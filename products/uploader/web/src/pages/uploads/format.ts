import { JALALI_MONTHS, toJalali } from '@kit/jalali'
import { currentLocale, type Lang } from '@kit/i18n'
import { n } from '@kit/lib'
import { Archive, FileText, Film, Image, Music, Mic, Clapperboard, Video, type LucideIcon } from 'lucide-react'

type T = (key: string, params?: Record<string, string | number>) => string

const KINDS: Record<string, [string, LucideIcon]> = {
  document: ['Document', FileText],
  photo: ['Photo', Image],
  video: ['Video', Video],
  audio: ['Audio', Music],
  voice: ['Voice message', Mic],
  animation: ['Animation', Clapperboard],
  video_note: ['Video message', Film],
  ref: ['ref', Archive],
}

export function kindLabel(kind: string, t: T): string {
  return t(KINDS[kind]?.[0] ?? 'File')
}
export function kindIcon(kind: string): LucideIcon {
  return KINDS[kind]?.[1] ?? FileText
}

/** 4.2 MB, 480 KB — the unit is a translated sentence, never a bare Latin abbreviation in fa. */
export function sizeText(bytes: number, t: T): string {
  const dec = (v: number) => n(v, { maximumFractionDigits: v < 10 ? 1 : 0 })
  if (bytes < 1024) return t('{n} bytes', { n: n(bytes) })
  if (bytes < 1024 * 1024) return t('{n} KB', { n: dec(bytes / 1024) })
  if (bytes < 1024 ** 3) return t('{n} MB', { n: dec(bytes / 1024 ** 2) })
  return t('{n} GB', { n: dec(bytes / 1024 ** 3) })
}

/** A Jalali date and time in Persian (via jalali.ts), a medium date elsewhere. */
export function dateTime(iso: string | undefined, lang: Lang): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (isNaN(d.getTime())) return '—'
  if (lang !== 'fa') return new Intl.DateTimeFormat(currentLocale, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
  const [jy, jm, jd] = toJalali(d.getFullYear(), d.getMonth() + 1, d.getDate())
  const digits = (v: number, pad = 0) => n(v, { useGrouping: false, minimumIntegerDigits: pad || 1 })
  return `${digits(jd)} ${JALALI_MONTHS[jm - 1]} ${digits(jy)}، ${digits(d.getHours(), 2)}:${digits(d.getMinutes(), 2)}`
}

/** "2 hours ago" in the page language. */
export function age(iso: string, now = Date.now()): string {
  const secs = Math.round((new Date(iso).getTime() - now) / 1000)
  const rtf = new Intl.RelativeTimeFormat(currentLocale, { numeric: 'auto' })
  const abs = Math.abs(secs)
  if (abs < 60) return rtf.format(0, 'second')
  if (abs < 3600) return rtf.format(Math.round(secs / 60), 'minute')
  if (abs < 86400) return rtf.format(Math.round(secs / 3600), 'hour')
  return rtf.format(Math.round(secs / 86400), 'day')
}

export const REASONS = ['', 'spam', 'inappropriate', 'duplicate', 'other'] as const
export function reasonLabel(r: string, t: T): string {
  switch (r) {
    case 'spam':
      return t('Spam')
    case 'inappropriate':
      return t('Inappropriate')
    case 'duplicate':
      return t('Duplicate')
    case 'other':
      return t('Other')
    default:
      return t('No reason')
  }
}
