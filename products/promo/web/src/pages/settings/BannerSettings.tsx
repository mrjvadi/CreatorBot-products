import { useState } from 'react'
import { Loader2 } from 'lucide-react'
import { api, type Setting } from '../../api'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { Notice, useToast } from '@kit/ui'
import { MinutesField } from '../../components/MinutesField'
import { TimeField } from '../../components/TimeField'
import { formatTime, parseTime } from '../../lib/schedule'

export const REMINDER = 'banners.reminder_minutes'
export const FROM = 'banners.default_from'
export const TO = 'banners.default_to'
export const BANNER_KEYS = [REMINDER, FROM, TO]

const current = (items: Setting[], key: string) => {
  const s = items.find((x) => x.key === key)
  return s ? (s.value === '' ? s.default : s.value) : ''
}

/** The reminder before a banner is posted and the hours a new campaign starts with: saved together, so they can never half-apply. */
export function BannerSettings({ items, onSaved }: { items: Setting[]; onSaved: (items: Setting[]) => void }) {
  const { t } = useT()
  const toast = useToast()
  const w = useRun()
  const [reminder, setReminder] = useState(current(items, REMINDER))
  const [from, setFrom] = useState(formatTime(Number(current(items, FROM))))
  const [to, setTo] = useState(formatTime(Number(current(items, TO))))
  const reminderBad = !(Number(reminder) >= 0 && Number(reminder) <= 120 && reminder !== '')
  const changed = reminder !== current(items, REMINDER) || parseTime(from) !== Number(current(items, FROM)) || parseTime(to) !== Number(current(items, TO))
  const custom = BANNER_KEYS.some((k) => items.find((x) => x.key === k)?.value !== '')

  const save = (values: Record<string, string>) =>
    void w.run('save', async () => {
      onSaved(await api.saveSettings(values))
      toast('ok', `${t('Saved')}. ${t('It reaches the sends within a minute.')}`)
    })
  const reset = () => {
    save({ [REMINDER]: '', [FROM]: '', [TO]: '' })
    const get = (k: string) => items.find((x) => x.key === k)?.default ?? ''
    setReminder(get(REMINDER))
    setFrom(formatTime(Number(get(FROM))))
    setTo(formatTime(Number(get(TO))))
  }

  return (
    <section className="card setting">
      <div className="card-head"><div><h2>{t('Banners')}</h2><p className="lead">{t('The reminder admins get before a banner goes out, and the hours a new campaign starts with.')}</p></div></div>
      <fieldset className="plain" disabled={w.busy !== null}>
        <MinutesField label={t('Remind before a send')} hint={t('Admins are told this many minutes before a banner is posted. 0 turns the reminder off.')} value={reminder} error={reminderBad ? 'Enter a whole number from 0 to 120' : undefined} onChange={setReminder} />
        <div className="window-times">
          <TimeField label={t('New campaigns start at')} value={from} onChange={setFrom} />
          <TimeField label={t('and end at')} value={to} onChange={setTo} />
        </div>
        <p className="muted small">{t('A new campaign starts with these hours every day; you can change them in the campaign.')}</p>
      </fieldset>
      {w.error && <Notice kind="error">{t(w.error)}</Notice>}
      <div className="btn-row">
        <button type="button" disabled={w.busy !== null || reminderBad || !changed || parseTime(from) === null || parseTime(to) === null} onClick={() => save({ [REMINDER]: reminder, [FROM]: String(parseTime(from)), [TO]: String(parseTime(to)) })}>
          {w.busy && <Loader2 className="spin" />} {t('Save')}
        </button>
        <button type="button" className="ghost" disabled={w.busy !== null || !custom} onClick={reset}>{t('Back to the standard')}</button>
      </div>
    </section>
  )
}
