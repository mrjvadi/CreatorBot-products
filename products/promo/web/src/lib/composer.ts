// The composer's model: its buttons as the keyboard editor moves them, the
// file's kind, and what stops a save. Pure.
import type { Layout } from '@kit/bottext/keyboard/layout'
import type { ButtonRows, LinkButton, MediaKind } from '../bannerApi'
import { rowsProblem } from './buttonRows'

export const MAX_IN_ROW = 2
export const MAX_ROWS = 5
export const MAX_FILE = 20 * 1024 * 1024
export const MAX_TEXT = 4096
export const MAX_CAPTION = 1024

export type Keys = { layout: Layout; buttons: Record<string, LinkButton>; next: number }

export function toKeys(rows: ButtonRows): Keys {
  let next = 0
  const buttons: Record<string, LinkButton> = {}
  const ids = rows.map((row) =>
    row.map((b) => {
      const id = `b${next++}`
      buttons[id] = b
      return id
    }),
  )
  return { layout: { rows: ids, off: [] }, buttons, next }
}

export const toRows = (k: Keys): ButtonRows => k.layout.rows.map((r) => r.map((id) => k.buttons[id]!))

/** A new button on a row of its own, or beside a lone last one when asked. */
export function addKey(k: Keys, beside: boolean): Keys {
  const id = `b${k.next}`
  const rows = k.layout.rows.map((r) => [...r])
  const last = rows[rows.length - 1]
  if (beside && last && last.length < MAX_IN_ROW) last.push(id)
  else rows.push([id])
  return { layout: { rows, off: [] }, buttons: { ...k.buttons, [id]: { text: '', url: 'https://' } }, next: k.next + 1 }
}

export function kindOf(file: File, asDocument: boolean): MediaKind {
  if (asDocument) return 'document'
  if (file.type === 'image/gif') return 'animation'
  if (file.type === 'image/jpeg' || file.type === 'image/png' || file.type === 'image/webp') return 'photo'
  if (file.type === 'video/mp4') return 'video'
  return 'document'
}

/** The first thing that stops a save, as a dictionary key. */
export function composeProblem(name: string, text: string, hasFile: boolean, rows: ButtonRows): string | undefined {
  if (name.trim() === '') return 'Give the banner a name'
  if (!hasFile && text.trim() === '') return 'Write a text or choose a file'
  if (text.length > (hasFile ? MAX_CAPTION : MAX_TEXT)) return 'The text is too long'
  if (rows.length > MAX_ROWS) return 'Use at most five rows of buttons'
  return rowsProblem(rows)
}
