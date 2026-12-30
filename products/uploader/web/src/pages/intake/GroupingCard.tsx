import { useState } from 'react'
import { Layers } from 'lucide-react'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Field, Switch, useToast } from '@kit/ui'
import { intakeApi, type Grouping } from '../../api/intake'

export function GroupingCard({ grouping, canEdit, onSaved }: { grouping: Grouping; canEdit: boolean; onSaved: (g: Grouping) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [wait, setWait] = useState(String(grouping.window))
  const seconds = Number(wait)
  const valid = Number.isInteger(seconds) && seconds >= grouping.min_window && seconds <= grouping.max_window

  async function save(on: boolean, window: number) {
    setBusy(true)
    try {
      onSaved(await intakeApi.saveGrouping(on, window))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card">
      <h2>
        <Layers /> {t('Group files that arrive together')}
      </h2>
      <p className="lead">{t('When you send several files to the bot, it waits for the last one and proposes codes by title, episode and quality. Nothing is made until you tap a choice.')}</p>
      <div className="rows">
        <Switch checked={grouping.on} disabled={!canEdit || busy} onChange={(on) => save(on, grouping.window)} label={t('Group arriving files')} />
      </div>
      {grouping.on && (
        <form
          className="in-wait"
          onSubmit={(e) => {
            e.preventDefault()
            if (valid) void save(true, seconds)
          }}
        >
          <Field label={t('Wait after the last file (seconds)')} hint={t('{a} to {b} seconds', { a: n(grouping.min_window), b: n(grouping.max_window) })}>
            <input type="number" inputMode="numeric" min={grouping.min_window} max={grouping.max_window} value={wait} disabled={!canEdit || busy} onChange={(e) => setWait(e.target.value)} />
          </Field>
          <button type="submit" className="secondary" disabled={!canEdit || busy || !valid || seconds === grouping.window}>
            {t('Save')}
          </button>
        </form>
      )}
    </section>
  )
}
