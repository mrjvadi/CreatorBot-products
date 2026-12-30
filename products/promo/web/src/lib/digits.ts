// Numbers typed or shown in a field: any digits in, Persian digits out. Pure.
import { n } from '@kit/lib'

const PERSIAN = '۰۱۲۳۴۵۶۷۸۹'
const ARABIC = '٠١٢٣٤٥٦٧٨٩'

/** Digits of any script to plain ASCII digits, everything else dropped. */
export function digitsOnly(s: string): string {
  let out = ''
  for (const c of s) {
    const p = PERSIAN.indexOf(c), a = ARABIC.indexOf(c)
    if (p >= 0) out += p
    else if (a >= 0) out += a
    else if (c >= '0' && c <= '9') out += c
  }
  return out
}

/** ASCII digits as the language shows them. */
export function showDigits(s: string): string {
  return s.replace(/\d/g, (d) => n(Number(d), { useGrouping: false }))
}
