// Tree helpers for the folder pages. The server is the authority on the
// rules (depth, no cycle); these only decide what to offer.

import type { Folder } from '../../api/folders'

export type Tree = {
  byId: Map<string, Folder>
  children: Map<string, string[]> // parent id ('' = top) -> ids in display order
}

export function buildTree(folders: Folder[]): Tree {
  const byId = new Map(folders.map((f) => [f.id, f]))
  const children = new Map<string, string[]>()
  for (const f of folders) {
    const p = f.parent_id && byId.has(f.parent_id) ? f.parent_id : ''
    children.set(p, [...(children.get(p) ?? []), f.id])
  }
  for (const ids of children.values()) {
    ids.sort((a, b) => {
      const x = byId.get(a)!
      const y = byId.get(b)!
      return x.sort_order - y.sort_order || x.title.localeCompare(y.title) || x.id.localeCompare(y.id)
    })
  }
  return { byId, children }
}

export function depthOf(t: Tree, id: string): number {
  let d = 0
  for (let cur = id; cur && d < 64; d++) cur = t.byId.get(cur)?.parent_id ?? ''
  return d
}

export function heightOf(t: Tree, id: string): number {
  let h = 0
  for (const c of t.children.get(id) ?? []) h = Math.max(h, heightOf(t, c))
  return h + 1
}

export function subtree(t: Tree, id: string): string[] {
  return [id, ...(t.children.get(id) ?? []).flatMap((c) => subtree(t, c))]
}

/** Folders depth-first in display order with their level (top = 1). */
export function flatten(t: Tree): { folder: Folder; depth: number }[] {
  const out: { folder: Folder; depth: number }[] = []
  const walk = (parent: string, depth: number) => {
    for (const id of t.children.get(parent) ?? []) {
      out.push({ folder: t.byId.get(id)!, depth })
      walk(id, depth + 1)
    }
  }
  walk('', 1)
  return out
}

/** Why `dest` cannot take `moving` ('' = fine). Mirrors code.Tree.CheckMove. */
export function cannotMove(t: Tree, moving: string, dest: string, maxDepth: number): 'self' | 'inside' | 'deep' | '' {
  if (!dest) return ''
  if (dest === moving) return 'self'
  if (subtree(t, moving).includes(dest)) return 'inside'
  if (depthOf(t, dest) + heightOf(t, moving) > maxDepth) return 'deep'
  return ''
}
