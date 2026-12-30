import { useState } from 'react'
import { Archive } from 'lucide-react'
import { call } from '../../api/core'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Notice, Skeleton, Switch, useToast } from '@kit/ui'
import { dateTime } from '../uploads/format'

type SyncState = { last_sync: string; items: number; error: string; in_group: boolean | null }
type ArchivePreferences = { available: boolean; enabled: boolean; sync?: SyncState }

export function SharedArchiveSettings() {
  const { t, lang } = useT()
  const toast = useToast()
  const [settings, reload, set] = useLoad(() => call<ArchivePreferences>('GET', 'api/shared-archive'), [])
  const [saving, setSaving] = useState(false)

  async function save(enabled: boolean) {
    setSaving(true)
    try {
      set(await call<ArchivePreferences>('PUT', 'api/shared-archive', { enabled }))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setSaving(false)
    }
  }

  const s = settings.state === 'ok' ? settings.data : null
  const status = s ? (s.enabled ? { cls: 'ok', text: t('On') } : s.available ? { cls: 'off', text: t('Off') } : { cls: 'warn', text: t('Not configured') }) : null
  return (
    <section className="card">
      <div className="card-head">
        <div className="md-title">
          <span className="row-ico violet" aria-hidden><Archive /></span>
          <h2>{t('Shared archive')}</h2>
        </div>
        {status && <span className={'pill ' + status.cls}>{status.text}</span>}
      </div>
      {settings.state === 'loading' && <Skeleton rows={2} />}
      {settings.state === 'error' && <Notice kind="error">
        {t(settings.error)} <button type="button" className="ghost" onClick={reload}>{t('Try again')}</button>
      </Notice>}
      {s && (s.enabled || s.available ? <div className="rows">
        <Switch
          checked={s.enabled}
          onChange={(enabled) => void save(enabled)}
          disabled={saving}
          label={t('Use the shared archive')}
          hint={t('New archive entries are added to the matching series and season.')}
        />
        {s.enabled && s.sync && <SyncStatus sync={s.sync} when={dateTime(s.sync.last_sync, lang)} />}
      </div> : <p className="muted small md-status">{t('The shared archive is not configured for this bot.')}</p>)}
    </section>
  )
}

function SyncStatus({ sync, when }: { sync: SyncState; when: string }) {
  const { t } = useT()
  return (
    <div className="stack">
      {sync.in_group === false && <Notice kind="error">
        {t('The bot is not a member of the archive group.')} {t('The platform adds bots to the group; ask the platform admin to add this bot, then check again.')}
      </Notice>}
      {sync.error && <Notice kind="error">{sync.error}</Notice>}
      <p className="muted small">
        {sync.last_sync ? t('Last sync: {when}', { when }) : t('The first sync has not finished yet.')}
        {' · '}{t('{n} files added from the archive', { n: sync.items })}
      </p>
    </div>
  )
}
