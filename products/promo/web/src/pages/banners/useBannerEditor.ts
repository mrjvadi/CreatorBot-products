import { useState } from 'react'
import { bannerApi, type Banner, type BannerTemplate } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { cleanRows } from '../../lib/buttonRows'
import { FIELD_TEXT, formFromBanner, problemsOf, toInput, type BannerForm, type Problems } from '../../lib/bannerForm'

/** The banner editor's form, its errors and the save. A refusal that names a field goes next to that field. */
export function useBannerEditor(banner: Banner, onSaved: (b: Banner) => void) {
  const [f, setForm] = useState<BannerForm>(() => formFromBanner(banner))
  const [problems, setProblems] = useState<Problems>({})
  const w = useRun()
  const set = (patch: Partial<BannerForm>) => {
    setForm((x) => ({ ...x, ...patch }))
    setProblems({})
  }
  const errors: Problems = { ...problems, ...(w.field ? { [w.field]: FIELD_TEXT[w.field] ?? 'The value is not valid' } : {}) }

  const save = async () => {
    const found = problemsOf(f)
    if (Object.keys(found).length > 0) return setProblems(found)
    const saved = await w.run('save', () => bannerApi.updateBanner(banner.id, toInput(f, banner.version)))
    if (saved) onSaved(saved)
  }

  /** Puts a template's options and buttons on the form; its minutes go on the replies in order. */
  const apply = (d: BannerTemplate) =>
    set({ keepAsLast: d.keep_as_last, pin: d.pin, deletePrevious: d.delete_previous, rows: d.buttons, replies: f.replies.map((r, i) => ({ ...r, minutes: String(d.reply_minutes[i] ?? r.minutes) })) })

  const template = (): BannerTemplate => ({
    keep_as_last: f.keepAsLast, pin: f.pin, delete_previous: f.deletePrevious, buttons: cleanRows(f.rows),
    reply_minutes: f.replies.map((r) => Math.max(1, Math.trunc(Number(r.minutes)) || 1)),
  })

  return { f, set, errors, run: w, save, apply, template }
}
