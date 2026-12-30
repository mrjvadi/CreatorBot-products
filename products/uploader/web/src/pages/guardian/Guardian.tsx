import { useState } from 'react'
import { CheckCircle2, ExternalLink, ShieldCheck, Unplug } from 'lucide-react'
import { guardianApi, type GuardianConn, type GuardianList, type GuardianMode } from '../../api/guardian'
import { useT } from '@kit/i18n'
import { describe, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton, Switch, useToast } from '@kit/ui'
import './guardian.css'

// The hub is mounted before "/bots/<instance>"; the guardian's own panel is
// another bot in the same list.
function hubHome(): string {
  const m = window.location.pathname.match(/^(.*?)\/bots\/[^/]+/)
  return (m ? (m[1] ?? '') : '') + '/'
}

// «ربات محافظ»: who sends people here with a signed ticket. The key and the
// "where membership is checked" choice are written by the guardian's own
// panel; here the owner decides whether a direct start is still allowed.
export function GuardianPage() {
  const { t } = useT()
  const [list, reload, setList] = useLoad(() => guardianApi.list(), [])
  const data = list.state === 'ok' ? list.data : null

  function replace(c: GuardianConn) {
    if (data) setList({ ...data, connections: data.connections.map((x) => (x.guardian_username === c.guardian_username ? c : x)) })
  }
  function remove(name: string) {
    if (data) setList({ ...data, connections: data.connections.filter((x) => x.guardian_username !== name) })
  }

  return (
    <div className="page-stack">
      <PageHead title={t('Guardian bot')} sub={t('A guardian bot checks people first, then sends them here with a one-time link.')} />

      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && (
        <Notice kind="error">
          {t(list.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}

      {data && data.connections.length === 0 && (
        <Empty title={t('No guardian is connected')} icon={ShieldCheck}>
          <p>{t('The connection is made from the guardian bot’s own panel: open it, choose this bot in “Connected bots” and press connect.')}</p>
          <a className="btn secondary" href={hubHome()}>
            <ExternalLink /> {t('Open the bots list')}
          </a>
        </Empty>
      )}

      {data?.connections.map((c) => (
        <ConnectionCard key={c.guardian_username} c={c} data={data} onChanged={replace} onRemoved={remove} />
      ))}
    </div>
  )
}

function ConnectionCard({ c, data, onChanged, onRemoved }: { c: GuardianConn; data: GuardianList; onChanged: (c: GuardianConn) => void; onRemoved: (n: string) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)
  const only = c.mode === 'guardian_only'

  async function setMode(mode: GuardianMode) {
    setBusy(true)
    try {
      onChanged(await guardianApi.patch(c.guardian_username, { mode }))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function disconnect() {
    setRemoving(false)
    setBusy(true)
    try {
      await guardianApi.remove(c.guardian_username)
      onRemoved(c.guardian_username)
      toast('ok', t('Disconnected'))
    } catch (e) {
      toast('error', t(describe(e)))
      setBusy(false)
    }
  }

  return (
    <section className="card" aria-label={c.guardian_username}>
      <div className="card-head">
        <div className="gd-head">
          <span className="row-ico" aria-hidden>
            <ShieldCheck />
          </span>
          <div className="gd-id">
            <a className="gd-title" href={`https://t.me/${c.guardian_username}`} target="_blank" rel="noreferrer">
              <bdi>@{c.guardian_username}</bdi>
            </a>
            <div className="gd-meta">
              <span className="pill ok"><CheckCircle2 /> {t('Connected')}</span>
              <span className="muted small">{t('since {when}', { when: when(c.connected_at) })}</span>
            </div>
          </div>
        </div>
        <button type="button" className="danger sm" disabled={busy} onClick={() => setRemoving(true)}>
          <Unplug /> {t('Disconnect')}
        </button>
      </div>

      {data.bot_username && c.target_username && c.target_username !== data.bot_username && (
        <Notice kind="warn">{t('This bot’s name changed after the connection. Links keep working; connect again from the guardian’s panel to update it.')}</Notice>
      )}

      <div className="rows">
        <Switch
          checked={only}
          disabled={busy}
          onChange={(v) => setMode(v ? 'guardian_only' : 'both')}
          label={t('Everyone must pass the guardian')}
          hint={only ? t('Someone who opens this bot directly is sent to the guardian. You, as an admin, still get in.') : t('Both ways work: through the guardian, or by opening this bot directly.')}
        />
        <div className="row-item gd-check">
          <div className="text">
            <div>{t('Where are the channels checked?')}</div>
            <div className="muted small gd-hint">
              {c.check_locks
                ? t('People who come through the guardian meet this bot’s channel locks here.')
                : t('People who come through the guardian are not asked again here. Someone who opens this bot directly still sees its locks.')}
            </div>
            <div className="muted small gd-hint">{t('This is changed from the guardian’s panel, so both bots always agree.')}</div>
            <a className="gd-link" href={hubHome()}>
              <ExternalLink /> {t('Open the guardian’s panel')}
            </a>
          </div>
          <span className={'pill ' + (c.check_locks ? 'accent' : 'violet')}>{c.check_locks ? t('In this bot') : t('In the guardian')}</span>
        </div>
      </div>

      <Confirm
        open={removing}
        title={t('Disconnect the guardian?')}
        body={t('Links from @{name} stop working here and everyone can open this bot directly again. You can connect again from the guardian’s panel.', { name: c.guardian_username })}
        confirmLabel={t('Disconnect')}
        onConfirm={disconnect}
        onClose={() => setRemoving(false)}
      />
    </section>
  )
}
