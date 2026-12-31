import { useEffect, useState } from 'react'
import { Activity, CheckCircle2, ListChecks, Save, XCircle } from 'lucide-react'
import { api, call, type Setting } from '../../api'
import { useMe } from '../../App'
import { PageHead } from '@kit/ui'
import { BotLanguage } from '@kit/botlang'
import { useT } from '@kit/i18n'
import { describe, Link, n, useLoad } from '@kit/lib'
import { Notice, Skeleton, Switch, useToast } from '@kit/ui'

export function SettingsPage() {
  const { t, lang } = useT()
  const me = useMe()
  const toast = useToast()
  const [list, reload, setList] = useLoad(() => api.settings(), [])
  const [status] = useLoad(() => (me.perms.stats ? api.status() : Promise.resolve(null)), [me.perms.stats])
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const can = me.perms.texts
  useEffect(() => {
    if (list.state === 'ok') setDraft(Object.fromEntries(list.data.map((i) => [i.key, i.value || i.default])))
  }, [list.state === 'ok' ? list.data : null]) // eslint-disable-line react-hooks/exhaustive-deps
  if (list.state === 'loading') return <Skeleton rows={4} />
  if (list.state === 'error') return <Notice kind="error" retry={reload}>{t(list.error)}</Notice>
  // The robot check is switched on the features page; one switch, one place.
  const items = list.data.filter((i) => i.key !== 'check.robot')
  const dirty = items.some((i) => (draft[i.key] ?? '') !== (i.value || i.default))
  async function save() {
    setBusy(true)
    try {
      const changed: Record<string, string> = {}
      for (const i of items) {
        const v = draft[i.key] ?? ''
        if (v !== (i.value || i.default)) changed[i.key] = v === i.default ? '' : v
      }
      setList(await api.saveSettings(changed))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  const name = (i: Setting) => (lang === 'fa' ? i.fa : i.en)
  const snap = status.state === 'ok' ? status.data?.snapshot : undefined
  return (
    <>
      <PageHead title={t('Settings')} sub={t('Extra checks before people get their file, and the health of the bot.')} />
      <div className="cols two-one">
        <div className="stack">
        <section className="card has-sticky">
          <div className="card-head">
            <div>
              <h2><ListChecks /> {t('Checks')}</h2>
              <p className="lead">
                {t('Locks, the robot check and ads are switched in')} <Link to="/features">{t('Features')}</Link>
              </p>
            </div>
          </div>
          <fieldset disabled={!can || busy} style={{ border: 0, padding: 0, margin: 0 }}>
            <div className="rows gd-rows">
              {items.map((i) =>
                i.kind === 'toggle' ? (
                  <Switch key={i.key} label={name(i)} checked={draft[i.key] === '1'} onChange={(v) => setDraft((d) => ({ ...d, [i.key]: v ? '1' : '0' }))} />
                ) : (
                  <label key={i.key} className="row-item num-row">
                    <span className="text">{name(i)}</span>
                    <input type="number" min={i.min} max={i.max} value={draft[i.key] ?? ''} onChange={(e) => setDraft((d) => ({ ...d, [i.key]: e.target.value }))} />
                  </label>
                ),
              )}
            </div>
          </fieldset>
          {can && (
            <div className="actions sticky">
              <button type="button" disabled={!dirty || busy} onClick={save}>
                <Save /> {t('Save')}
              </button>
            </div>
          )}
        </section>
        {me.perms.texts && <BotLanguage call={call} />}
        </div>
        {me.perms.stats && (
          <section className="card">
            <div className="card-head">
              <div>
                <h2><Activity /> {t('Bot status')}</h2>
                <p className="lead">{t('Live signal from the running bot.')}</p>
              </div>
            </div>
            {status.state === 'loading' && <Skeleton rows={2} />}
            {status.state === 'ok' && status.data && (
              <>
                <div className="dep-row">
                  {status.data.deps.map((d) => (
                    <span key={d.name} className={'pill ' + (d.ok ? 'ok' : 'off')}>
                      {d.ok ? <CheckCircle2 /> : <XCircle />} {t('dep.' + d.name)}
                    </span>
                  ))}
                </div>
                {snap?.signal ? (
                  <div className="g-kv">
                    <div className="kv"><span>{t('Version')}</span><b><bdi dir="ltr">{snap.version}</bdi></b></div>
                    <div className="kv"><span>{t('Memory')}</span><b>{n(Math.round(snap.rss_bytes / (1 << 20)))} <bdi dir="ltr">MB</bdi></b></div>
                    <div className="kv"><span>{t('Requests last minute')}</span><b>{n(snap.updates_last_minute)}</b></div>
                  </div>
                ) : (
                  <Notice kind="warn">{t('No signal from the bot.')}</Notice>
                )}
                {snap?.last_error && (
                  <p className="muted small" style={{ marginTop: 12 }}>{t('Last problem')}: <code>{snap.last_error}</code></p>
                )}
              </>
            )}
          </section>
        )}
      </div>
    </>
  )
}
