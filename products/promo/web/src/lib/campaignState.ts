// How a campaign's state reads on screen. Pure.
import type { CampaignState } from '../bannerApi'

export type StateLook = { label: string; tone: 'ok' | 'warn' | 'info' | 'off' | ''; icon: 'play' | 'pause' | 'draft' | 'end' }

/** Dictionary keys for the labels. */
export const CAMPAIGN_LOOK: Record<CampaignState, StateLook> = {
  running: { label: 'Running', tone: 'ok', icon: 'play' },
  paused: { label: 'Paused', tone: 'warn', icon: 'pause' },
  draft: { label: 'Draft', tone: 'info', icon: 'draft' },
  ended: { label: 'Ended', tone: '', icon: 'end' },
}

export type CampaignFilter = 'all' | CampaignState
export const CAMPAIGN_FILTERS: { key: CampaignFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'running', label: 'Running' },
  { key: 'paused', label: 'Paused' },
  { key: 'draft', label: 'Draft' },
  { key: 'ended', label: 'Ended' },
]

/** The sentence for how a campaign ended. */
export const endedText = (reason: '' | 'date' | 'manual' | 'count'): string => (reason === 'count' ? 'Ended after its last send' : reason === 'date' ? 'Ended on its end date' : reason === 'manual' ? 'Ended by an admin' : 'Ended')
