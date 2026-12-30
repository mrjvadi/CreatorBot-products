import { useEffect, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { ApiError, api, call, type Setting } from '../../api'
import { BotLanguage } from '@kit/botlang'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import { HelpTip } from '../../components/HelpTip'
import { digits } from '../../lib/fmt'

const GROUPS: { title: string; lead: string; keys: string[] }[] = [
  { title: 'Extras', lead: 'What customers pay to add to a service they already have. 0 means it is not sold.', keys: ['extra_gb_price', 'extra_day_price', 'move_fee'] },
  { title: 'Services', lead: 'How new accounts are named and when customers are reminded or cleaned up.', keys: ['username_pattern', 'reminder_days', 'reminder_percent', 'grace_days', 'share_ip_limit'] },
]

export function SettingsPage() {
  const { t } = useT()
  const toast = useToast()
  const [list, reload, set] = useLoad(() => api.settings(), [])
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [bad, setBad] = useState('')
  useEffect(() => setDraft({}), [list])
  const items = list.state === 'ok' ? list.data : []
  const dirty = Object.keys(draft)
  const value = (s: Setting) => draft[s.key] ?? s.value

  async function save() {
    setBusy(true); setError(''); setBad('')
    try {
      set(await api.saveSettings(draft))
      toast('ok', t('Saved'))
    } catch (e) {
      setError(describe(e))
      if (e instanceof ApiError) setBad(e.field)
    } finally { setBusy(false) }
  }
  const edit = (s: Setting, v: string) => setDraft((d) => (v === s.value ? Object.fromEntries(Object.entries(d).filter(([k]) => k !== s.key)) : { ...d, [s.key]: v }))

  return (
    <div className="page-stack has-sticky">
      <PageHead title={t('Settings')} sub={<>{t('Leave a field empty to use its default.')} <a href="#/sales/payment">{t('Payment methods are under Plans and sales.')}</a></>} />
      {list.state === 'loading' && <Skeleton rows={6} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && GROUPS.map((g) => {
        const rows = g.keys.map((k) => items.find((s) => s.key === k)).filter((s): s is Setting => !!s)
        return (
          <section key={g.title} className="card">
            <div className="card-head"><div><h2>{t(g.title)}</h2><p className="lead">{t(g.lead)}</p></div></div>
            {g.title === 'Services' && <><><HelpTip id="usernamePattern" /><HelpTip id="shareLimit" /></></>}
            <div className="settings-grid">
              {rows.map((s) => (
                <Field key={s.key} label={s.fa} hint={s.default && !s.text ? t('Default: {v}', { v: s.default }) : undefined}>
                  <input className={s.number || s.key === 'username_pattern' ? 'ltr' : undefined} inputMode={s.number ? 'numeric' : undefined} value={value(s)} placeholder={s.default}
                    onChange={(e) => edit(s, s.number ? digits(e.target.value) : e.target.value)} aria-invalid={bad === s.key} />
                </Field>
              ))}
            </div>
          </section>
        )
      })}
      {error && <Notice kind="error">{t(error)}</Notice>}
      <BotLanguage call={call} />
      {dirty.length > 0 && (
        <div className="savebar" role="region" aria-label={t('Unsaved changes')}>
          <span className="savebar-msg"><span className="dot" /> {t('{n} unsaved changes', { n: dirty.length })}</span>
          <div className="savebar-actions">
            <button type="button" className="secondary" disabled={busy} onClick={() => setDraft({})}>{t('Discard')}</button>
            <button type="button" disabled={busy} onClick={() => void save()}>{busy && <Loader2 className="spin" />} {t('Save')}</button>
          </div>
        </div>
      )}
    </div>
  )
}
