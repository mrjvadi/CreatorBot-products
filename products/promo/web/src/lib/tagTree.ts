// The tree of channel tags. Pure.
import type { ChatTag } from '../bannerApi'

export type TagRow = { tag: ChatTag; depth: number }

const byName = (a: ChatTag, b: ChatTag) => a.name.localeCompare(b.name, 'fa')

function childrenOf(tags: ChatTag[]): Map<number, ChatTag[]> {
  const known = new Set(tags.map((x) => x.id))
  const kids = new Map<number, ChatTag[]>()
  for (const tag of [...tags].sort(byName)) {
    // A parent that is gone makes the tag a root, so it never disappears from the screen.
    const parent = known.has(tag.parent_id) && tag.parent_id !== tag.id ? tag.parent_id : 0
    kids.set(parent, [...(kids.get(parent) ?? []), tag])
  }
  return kids
}

/** Every tag once, parents before their children, siblings by name. */
export function treeRows(tags: ChatTag[]): TagRow[] {
  const kids = childrenOf(tags)
  const seen = new Set<number>()
  const out: TagRow[] = []
  const walk = (parent: number, depth: number) => {
    for (const tag of kids.get(parent) ?? []) {
      if (seen.has(tag.id)) continue
      seen.add(tag.id)
      out.push({ tag, depth })
      walk(tag.id, depth + 1)
    }
  }
  walk(0, 0)
  return out
}

/** The tag and every tag below it. */
export function withDescendants(tags: ChatTag[], id: number): Set<number> {
  const out = new Set([id])
  for (let grew = true; grew; ) {
    grew = false
    for (const x of tags) {
      if (!out.has(x.id) && out.has(x.parent_id)) {
        out.add(x.id)
        grew = true
      }
    }
  }
  return out
}

/** «فیلم › اکشن»: the tag's name with its parents'. */
export function pathName(tags: ChatTag[], id: number): string {
  const names: string[] = []
  const seen = new Set<number>()
  for (let cur = tags.find((x) => x.id === id); cur && !seen.has(cur.id); cur = tags.find((x) => x.id === cur?.parent_id)) {
    seen.add(cur.id)
    names.unshift(cur.name)
  }
  return names.join(' › ')
}
