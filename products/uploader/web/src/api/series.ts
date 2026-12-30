// Series (a folder sold as a multi-episode set). Mirrors internal/web/series.go.

import { call } from './core'
import type { Currency } from './payments'

export type Series = {
  id: number
  folder_id: string
  title: string
  description: string
  has_cover: boolean
  currency: Currency
  /** "" = not sold as a whole */
  price_series: string
  /** "" = episodes are not sold one by one */
  price_episode: string
  free: boolean
  sort_order: number
  visible: boolean
  episodes: number
  whole_buyers: number
  episode_sales: number
  revenue: string
}
export type Episode = { code_id: string; slug: string; title: string; folder_id: string; folder_title: string; items: number; added_at: string }
export type SeriesDetail = Series & { episode_list: Episode[] }
export type SeriesIn = {
  folder_id?: string
  title: string
  description: string
  currency: Currency
  price_series: string
  price_episode: string
  sort_order: number
  visible: boolean
}

const base = (id: number) => `api/series/${id}`

export const seriesApi = {
  list: () => call<{ series: Series[] }>('GET', 'api/series'),
  get: (id: number) => call<SeriesDetail>('GET', base(id)),
  create: (b: SeriesIn) => call<Series>('POST', 'api/series', b),
  update: (id: number, b: SeriesIn) => call<Series>('PUT', base(id), b),
  remove: (id: number) => call<{ ok: boolean }>('DELETE', base(id)),
  askCover: (id: number) => call<{ waiting: boolean }>('POST', `${base(id)}/cover`),
  clearCover: (id: number) => call<{ ok: boolean }>('DELETE', `${base(id)}/cover`),
  order: (id: number, codes: string[]) => call<{ ok: boolean }>('PUT', `${base(id)}/episodes/order`, { codes }),
  grant: (id: number, telegram_id: number, code_id = '') => call<{ ok: boolean }>('POST', `${base(id)}/grant`, { telegram_id, code_id }),
}
