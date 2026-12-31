import { useState } from 'react'
import { Clock, Loader2 } from 'lucide-react'
import { api, call, type Setting } from '../../api'
import { BotLanguage } from '@kit/botlang'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { digitsOnly, showDigits } from '../../lib/digits'
import { Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import { BANNER_KEYS, BannerSettings } from './BannerSettings'

export function SettingsPage() {
  const { t } = useT()
  const me = useMe()
  const [list, reload, set] = useLoad(() => api.settings(), [])
  return (
    <div className="page-stack">
      <PageHead title={t('Settings')} sub={t('How the bot behaves.')} />
      {list.state === 'loading' && <Skeleton rows={2} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      <div className="pr-grid wide">
        {list.state === 'ok' && (
          <section className="card">
            <div className="card-head">
              <h2>{t('Buttons on a bot')}</h2>
            </div>
            <div className="pr-grid">
              {list.data.filter((s) => !BANNER_KEYS.includes(s.key)).map((s) => (
                <SettingRow key={s.key} s={s} onSaved={(items) => set(items)} />
              ))}
            </div>
          </section>
        )}
        {list.state === 'ok' && list.data.some((s) => BANNER_KEYS.includes(s.key)) && <BannerSettings key={list.data.map((s) => s.value).join('|')} items={list.data} onSaved={set} />}
        <BotLanguage call={call} />
        <section className="card">
          <p className="ok-line">
            <Clock aria-hidden /> {t('Hours are in Tehran time ({zone}). It cannot be changed.', { zone: me.timezone })}
          </p>
        </section>
      </div>
    </div>
  )
}

/** One number setting: saved with its own button, "reset" goes back to the default. */
function SettingRow({ s, onSaved }: { s: Setting; onSaved: (items: Setting[]) => void }) {
  const { t } = useT()
  const toast = useToast()
  const current = s.value === '' ? s.default : s.value
  const [text, setText] = useState(current)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const value = Number(text)
  const bad = text === '' || !Number.isInteger(value) || value < s.min || value > s.max

  async function save(v: string) {
    setBusy(true)
    setError('')
    try {
      onSaved(await api.saveSettings({ [s.key]: v }))
      toast('ok', `${t('Saved')}. ${t('It reaches the bots within a minute.')}`)
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="setting">
      <Field label={t(s.fa)} hint={t('From {min} to {max}. 0 turns every button off. The standard is {d}.', { min: n(s.min), max: n(s.max), d: n(Number(s.default)) })}>
        <input className="ltr narrow" inputMode="numeric" value={showDigits(text)} disabled={busy} aria-invalid={bad} onChange={(e) => setText(digitsOnly(e.target.value))} />
      </Field>
      {bad && <p className="field-error" role="alert">{t('Enter a whole number in the range.')}</p>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      <div className="btn-row">
        <button type="button" disabled={busy || bad || text === current} onClick={() => save(text)}>
          {busy && <Loader2 className="spin" />} {t('Save')}
        </button>
        <button type="button" className="ghost" disabled={busy || s.value === ''} onClick={() => { setText(s.default); void save('') }}>
          {t('Back to the standard')}
        </button>
      </div>
    </div>
  )
}
