import { useState } from 'react'
import { api, call, type Setting } from '../../api'
import { BotLanguage } from '@kit/botlang'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { InstantTag, Notice, PageHead, Skeleton, Switch } from '@kit/ui'

const LABELS: Record<string, { label: string; hint: string }> = {
  'channels.auto_invite_link': {
    label: 'In new channels, the bot makes the join link',
    hint: 'So other bots can show people where to join. Each channel can be changed on the channels page.',
  },
}

export function SettingsPage() {
  const { t } = useT()
  const [list, reload, set] = useLoad(() => api.settings(), [])
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')

  async function flip(s: Setting, on: boolean) {
    setBusy(s.key)
    setError('')
    try {
      set(await api.saveSettings({ [s.key]: on ? '1' : '0' }))
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(null)
    }
  }

  return (
    <div className="page-stack">
      <PageHead title={t('Settings')} sub={t('How the bot behaves in new channels.')} />
      {list.state === 'loading' && <Skeleton rows={2} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      <div className="mb-grid wide">
      {list.state === 'ok' && (
        <section className="card">
          <div className="card-head">
            <h2>{t('Behaviour')}</h2>
            <InstantTag />
          </div>
          <div className="rows mb-rows">
            {/* Channel notices are switched on the features page; one switch, one place. */}
            {list.data.filter((s) => s.key !== 'notify.channel_state').map((s) => {
              const text = LABELS[s.key]
              return <Switch key={s.key} label={text ? t(text.label) : s.key} hint={text ? t(text.hint) : undefined} checked={s.on} disabled={busy !== null} onChange={(v) => flip(s, v)} />
            })}
          </div>
          {error && <Notice kind="error">{t(error)}</Notice>}
        </section>
      )}
      <BotLanguage call={call} />
      </div>
    </div>
  )
}
