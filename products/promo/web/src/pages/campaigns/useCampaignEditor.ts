import { useState } from 'react'
import { bannerApi, type Campaign, type CampaignTemplate } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { applyTemplate, emptyCampaign, FIELD_TEXT, formFromCampaign, problemsOf, timingOf, toInput, type CampaignForm, type Problems } from '../../lib/campaignForm'
import type { WindowDraft } from '../../lib/adForm'

export type SaveHow = 'save' | 'start'

// Server field names the editor shows under another control.
const SECTION: Record<string, string> = { tags: 'target', chats: 'target' }

/** The campaign editor's form, its errors and the save. A refusal that names a field goes next to that field; "stale" opens the reload dialog. */
export function useCampaignEditor(campaign: Campaign | null, firstWindow: WindowDraft, onSaved: (c: Campaign) => void) {
  const [f, setForm] = useState<CampaignForm>(() => (campaign ? formFromCampaign(campaign) : emptyCampaign(firstWindow)))
  const [problems, setProblems] = useState<Problems>({})
  const w = useRun()
  const set = (patch: Partial<CampaignForm>) => {
    setForm((x) => ({ ...x, ...patch }))
    setProblems({})
  }
  const server: Problems = w.field ? { [SECTION[w.field] ?? w.field]: FIELD_TEXT[w.field] ?? 'The value is not valid' } : {}
  const errors: Problems = { ...problems, ...server }

  async function save(how: SaveHow) {
    const found = problemsOf(f)
    if (Object.keys(found).length > 0) return setProblems(found)
    const saved = await w.run(how, async () => {
      const input = toInput(f, campaign?.version ?? 0)
      let c = campaign ? await bannerApi.updateCampaign(campaign.id, input) : await bannerApi.createCampaign(input)
      if (how === 'start' && c.state !== 'running') c = await bannerApi.changeCampaign(c.id, c.version, 'resume')
      return c
    })
    if (saved) onSaved(saved)
  }

  return { f, set, errors, run: w, save, apply: (t: CampaignTemplate) => setForm((x) => applyTemplate(x, t)), template: (): CampaignTemplate => timingOf(f) }
}
