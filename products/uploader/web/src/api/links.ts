// The named links of a code. Shapes mirror internal/web/code_links.go.

import { call } from './core'

export type LinkState = 'ok' | 'off' | 'expired' | 'full'

export type CodeLink = {
  id: number
  name: string
  payload: string
  active: boolean
  expires_at: string | null
  /** 0: no limit. */
  max_people: number
  state: LinkState
  opened: number
  received: number
  downloads: number
}

export type CodeLinks = { links: CodeLink[]; named_only: boolean }

export type LinkInput = {
  name?: string
  active?: boolean
  /** RFC 3339; '' removes the expiry. */
  expires_at?: string
  /** 0 removes the limit. */
  max_people?: number
}

const base = (slug: string) => `api/codes/${encodeURIComponent(slug)}/links`

export const linksApi = {
  list: (slug: string) => call<CodeLinks>('GET', base(slug)),
  create: (slug: string, l: LinkInput) => call<CodeLink>('POST', base(slug), l),
  patch: (slug: string, id: number, l: LinkInput) => call<CodeLink>('PATCH', `${base(slug)}/${id}`, l),
  remove: (slug: string, id: number) => call<{ ok: boolean }>('DELETE', `${base(slug)}/${id}`),
  setNamedOnly: (slug: string, named_only: boolean) => call<{ named_only: boolean }>('PUT', `${base(slug)}/settings`, { named_only }),
}
