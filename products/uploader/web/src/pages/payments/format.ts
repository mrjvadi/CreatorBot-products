import type { Currency } from '../../api/payments'
import { currentLocale } from '@kit/i18n'

type T = (key: string, params?: Record<string, string | number>) => string

export function currencyLabel(c: Currency, t: T): string {
  return { IRT: t('Toman'), TON: 'TON', TRON: 'TRX', XTR: t('Stars') }[c]
}

// amountText shows a decimal string (what the API sends) with grouped,
// locale digits. It only changes how the text looks: the value that is sent
// back to the API is never this string.
export function amountText(v: string): string {
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec(String(v).trim())
  if (!m) return String(v)
  const digit = (d: string) => Number(d).toLocaleString(currentLocale)
  const int = BigInt(m[2]!).toLocaleString(currentLocale)
  const frac = m[3] ? (currentLocale.startsWith('fa') ? '٫' : '.') + [...m[3]].map(digit).join('') : ''
  return (m[1] ? '-' : '') + int + frac
}
