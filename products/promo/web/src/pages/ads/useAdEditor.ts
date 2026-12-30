import { useState } from 'react'
import { api, ApiError, type Ad } from '../../api'
import { describe } from '@kit/lib'
import { emptyForm, formFromAd, problemsOf, toInput, type Form, type Problems } from '../../lib/adForm'

export type SaveHow = 'save' | 'start'

// Server field names that the editor shows under another field's control.
const SECTION: Record<string, string> = { chat_id: 'url', stop_after_joins: 'stopAfter', stop_after_views: 'stopViews' }

/** The editor's form, its errors and the save. A refusal with a field goes next to that field; "stale" opens the reload dialog. */
export function useAdEditor(ad: Ad | null, onSaved: (a: Ad) => void) {
  const [f, setForm] = useState<Form>(() => (ad ? formFromAd(ad) : emptyForm()))
  const [errors, setErrors] = useState<Problems>({})
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<SaveHow | null>(null)
  const [stale, setStale] = useState(false)
  const [version, setVersion] = useState(ad?.version ?? 0)

  const set = (patch: Partial<Form>) => {
    setForm((x) => ({ ...x, ...patch }))
    setErrors({})
  }

  async function save(how: SaveHow) {
    const found = problemsOf(f)
    setError('')
    if (Object.keys(found).length > 0) return setErrors(found)
    setBusy(how)
    try {
      const input = toInput(f, version)
      let saved = (ad ? await api.updateAd(ad.id, input) : await api.createAd(input)).ad
      if (how === 'start' && saved.state !== 'active') saved = (await api.changeAd(saved.id, saved.version, 'resume')).ad
      setVersion(saved.version)
      onSaved(saved)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'stale') setStale(true)
      else if (e instanceof ApiError && e.code === 'invalid' && e.field) setErrors({ [SECTION[e.field] ?? e.field]: FIELD_TEXT[e.field] ?? 'The value is not valid' })
      else setError(describe(e))
    } finally {
      setBusy(null)
    }
  }

  return { f, set, errors, error, busy, save, stale }
}

/** What each field the server can refuse means to the person editing it. */
const FIELD_TEXT: Record<string, string> = {
  chat_id: 'The channel is not valid',
  title: 'Give the channel a name',
  url: 'The link must start with https://t.me/',
  label: 'The button text is too long',
  style: 'Choose one of the three styles',
  mandatory: 'A mandatory button needs a channel to check',
  windows: 'The days or times are out of range',
  dates: 'The end must be after the start',
  priority: 'The priority must be between 0 and 100',
  stop_after_joins: 'The joins limit is out of range',
  stop_after_views: 'The viewers limit is out of range',
  target: 'Choose who gets this button',
}
