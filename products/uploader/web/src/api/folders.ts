// Folders (Lane F). Mirrors internal/web/folders.go.

import { call } from './core'

const enc = encodeURIComponent

export type Folder = {
  id: string
  title: string
  /** '' = top level */
  parent_id: string
  sort_order: number
  /** Codes directly in this folder. */
  codes: number
  created_at: string
  updated_at: string
}

export type FolderTree = {
  folders: Folder[]
  /** Codes that are in no folder. */
  root_codes: number
  max_depth: number
  max_title: number
}

export type FolderCode = { slug: string; title: string; items: number; enabled: boolean }

/** parent: move up one level; cascade: delete subfolders too. Codes are never deleted. */
export type DeleteMode = 'forbid' | 'parent' | 'cascade'

export type CodeFolder = { folder_id: string; path: { id: string; title: string }[] }

export const foldersApi = {
  tree: () => call<FolderTree>('GET', 'api/folders'),
  create: (title: string, parent_id: string) => call<Folder>('POST', 'api/folders', { title, parent_id }),
  rename: (id: string, title: string) => call<Folder>('PUT', `api/folders/${enc(id)}`, { title }),
  move: (id: string, parent_id: string) => call<Folder>('PUT', `api/folders/${enc(id)}`, { parent_id }),
  reorder: (parent_id: string, order: string[]) => call<{ ok: boolean }>('PUT', 'api/folders/order', { parent_id, order }),
  remove: (id: string, mode: DeleteMode) =>
    call<{ removed_folders: number; moved_folders: number; moved_codes: number }>('DELETE', `api/folders/${enc(id)}?mode=${mode}`),
  /** id '' = the codes that are in no folder. */
  codes: (id: string) => call<FolderCode[]>('GET', `api/folders/${id ? enc(id) : 'root'}/codes`),
  moveCodes: (slugs: string[], folder_id: string) => call<{ moved: number }>('POST', 'api/folders/move-codes', { slugs, folder_id }),
  ofCode: (slug: string) => call<CodeFolder>('GET', `api/codes/${enc(slug)}/folder`),
  setCodeFolder: (slug: string, folder_id: string) => call<{ folder_id: string }>('PUT', `api/codes/${enc(slug)}/folder`, { folder_id }),
}
