// Numbers, money, volume and dates for the VPN panel. Pure; digits follow the
// language through @kit/lib's n().
import { n, when } from '@kit/lib'
import type { Money } from '../api'

type T = (key: string, params?: Record<string, string | number>) => string

const GIB = 1024 ** 3

/** The word for a currency code; an unknown code is shown as it is. */
export function unit(cur: string, t: T): string {
  return cur === 'IRT' ? t('Toman') : cur === 'USD' ? t('Dollar') : cur === 'TON' ? 'TON' : cur
}

export function money(v: number, cur: string, t: T): string {
  return `${n(v)} ${unit(cur, t)}`
}

/** Bytes as gigabytes with one decimal at most; 0 means unlimited when `zeroIsUnlimited`. */
export function gb(bytes: number, t: T, zeroIsUnlimited = false): string {
  if (bytes === 0 && zeroIsUnlimited) return t('Unlimited')
  return `${n(bytes / GIB, { maximumFractionDigits: bytes / GIB < 10 ? 1 : 0 })} ${t('GB')}`
}

/** Whole days until `iso`; negative when it passed; null for "never". */
export function daysLeft(iso: string | null, now = Date.now()): number | null {
  if (!iso) return null
  const ms = new Date(iso).getTime() - now
  return Number.isNaN(ms) ? null : Math.ceil(ms / 86_400_000)
}

/** The largest amount of a Money map, for tiles that show one number. */
export function entries(m: Money | undefined): [string, number][] {
  return Object.entries(m ?? {}).sort((a, b) => b[1] - a[1])
}

export { when }

export { digits } from '@kit/discount'

/** A Telegram handle that keeps its «@» on the left inside right-to-left text. */
export const handle = (name: string | number): string => (typeof name === 'string' && name ? `\u2066@${name}\u2069` : String(name))
