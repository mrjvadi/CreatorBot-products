import { useState } from 'react'
import { AlertTriangle, CheckCircle2, LogIn, LogOut, Loader2, Megaphone, RefreshCw, UserPlus } from 'lucide-react'
import { api, type Channel } from '../../api'
import { useT } from '@kit/i18n'
import { describe, n, when } from '@kit/lib'
import { CopyButton, Notice, Switch } from '@kit/ui'
import { standingOf } from '../../lib/channelState'
import { ChannelLink } from './ChannelLink'

type Props = { channel: Channel; canEdit: boolean; stats: boolean; onChange: (c: Channel) => void }

function TodayLine({ today }: { today: Channel['today'] }) {
  const { t } = useT()
  return (
    <ul className="today" aria-label={t('Today')}>
      <li className="muted">{t('Today')}:</li>
      <li><LogIn aria-hidden /> {t('Joined')} <b>{n(today.joined)}</b></li>
      <li><LogOut aria-hidden /> {t('Left')} <b>{n(today.left)}</b></li>
      <li><UserPlus aria-hidden /> {t('Requests')} <b>{n(today.requested)}</b></li>
    </ul>
  )
}

/** One channel: its standing, what to do about it, and its two controls. */
export function ChannelRow({ channel: c, canEdit, stats, onChange }: Props) {
  const { t } = useT()
  const s = standingOf(c)
  const [busy, setBusy] = useState<'accept' | 'recheck' | null>(null)
  const [error, setError] = useState('')

  async function run(what: 'accept' | 'recheck', op: () => Promise<Channel>) {
    setBusy(what)
    setError('')
    try {
      onChange(await op())
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(null)
    }
  }

  return (
    <section className="card channel">
      <header className="channel-head">
        <span className={'row-ico ' + s.tone} aria-hidden>
          <Megaphone />
        </span>
        <div className="grow">
          <div className="title">{c.title || c.chat_id}</div>
          <div className="meta">
            {c.username && <bdi dir="ltr">@{c.username}</bdi>}
            {!c.username && <bdi dir="ltr">{c.chat_id}</bdi>}
            <span className={'pill ' + s.tone}>
              {s.tone === 'ok' ? <CheckCircle2 aria-hidden /> : <AlertTriangle aria-hidden />} {t(s.label)}
            </span>
          </div>
          {stats && <TodayLine today={c.today} />}
        </div>
      </header>

      {s.tone !== 'ok' && (
        <div className="channel-fix" role="note">
          <strong>{t(s.reason)}</strong>
          <span>{t(s.fix)}</span>
          {c.lost_at && <span className="muted small">{t('Since {when}', { when: when(c.lost_at) })}</span>}
        </div>
      )}

      {canEdit ? (
        <div className="rows">
          <Switch
            label={t('Join requests are accepted too')}
            hint={t('For channels where people send a request instead of joining at once.')}
            checked={c.accept_requests}
            disabled={busy !== null}
            onChange={(v) => run('accept', () => api.patchChannel(c.chat_id, { accept_requests: v }).then((r) => r.channel))}
          />
        </div>
      ) : (
        <p className="muted small">{c.accept_requests ? t('Join requests are accepted too') : t('Only real joins count')}</p>
      )}

      <div className="channel-foot">
        {c.invite_url ? (
          <span className="linkbox">
            <span className="url">{c.invite_url}</span>
          </span>
        ) : (
          <p className="muted small">{t('No invite link yet. It is made when the bot is an admin of the channel.')}</p>
        )}
        <div className="channel-actions">
          {c.invite_url && <CopyButton text={c.invite_url} label={t('Copy invite link')} />}
          {canEdit && (
            <button type="button" className="ghost" disabled={busy !== null} onClick={() => run('recheck', () => api.recheck(c.chat_id))}>
              {busy === 'recheck' ? <Loader2 className="spin" /> : <RefreshCw />} {t('Check again')}
            </button>
          )}
        </div>
      </div>
      {canEdit && <ChannelLink key={c.link_source + c.link_url} channel={c} onChange={onChange} />}
      {error && <Notice kind="error">{t(error)}</Notice>}
    </section>
  )
}
