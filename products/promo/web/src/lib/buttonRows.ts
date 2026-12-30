// Link-button rows under a banner or under a channel's posts: the limits the server holds, said before asking it. Pure.
import type { ButtonRows, LinkButton } from '../bannerApi'

export const MAX_ROWS = 5
export const MAX_IN_ROW = 3
export const MAX_TEXT = 64
export const MAX_URL = 512

/** The first problem of a button as an English sentence (dictionary key), or undefined. */
export function buttonProblem(b: LinkButton): string | undefined {
  if (b.text.trim() === '') return 'Give every button a text'
  if (b.text.length > MAX_TEXT) return 'The button text is too long'
  if (!b.url.startsWith('https://') || /\s/.test(b.url) || b.url.length > MAX_URL) return 'The link must start with https:// and have no spaces'
  return undefined
}

/** The first problem of all the rows, or undefined. */
export function rowsProblem(rows: ButtonRows): string | undefined {
  if (rows.length > MAX_ROWS) return 'Use at most five rows of buttons'
  for (const row of rows) {
    if (row.length === 0) return 'Remove the empty row'
    for (const b of row) {
      const p = buttonProblem(b)
      if (p) return p
    }
  }
  return undefined
}

/** Rows as the server stores them: texts trimmed, empty rows gone. */
export const cleanRows = (rows: ButtonRows): ButtonRows =>
  rows.map((r) => r.map((b) => ({ ...b, text: b.text.trim(), url: b.url.trim() }))).filter((r) => r.length > 0)

/** A copy of the list with the item at i moved by delta places; unchanged at the ends. */
export function move<T>(list: T[], i: number, delta: number): T[] {
  const j = i + delta
  const item = list[i]
  if (item === undefined || j < 0 || j >= list.length) return list
  const out = [...list]
  out.splice(i, 1)
  out.splice(j, 0, item)
  return out
}
