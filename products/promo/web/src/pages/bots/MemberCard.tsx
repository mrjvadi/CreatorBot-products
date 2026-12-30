import { useState } from 'react'
import { AlertTriangle, CheckCircle2, Loader2, Unplug, UsersRound } from 'lucide-react'
import { linkProblem, type Pair } from '@kit/pairing'
import { pairing } from '../../api'
import { useT } from '@kit/i18n'
import { describe, when } from '@kit/lib'
import { Confirm, Empty, Notice, useToast } from '@kit/ui'

type Props = { members: Pair[]; onChanged: () => void }

/**
 * The member bots this bot asks. Promo is the CONSUMER here: the connection is
 * made from the member bot's own panel, so this card lists and disconnects.
 */
export function MemberCard({ members, onChanged }: Props) {
  const { t } = useT()
  const toast = useToast()
  const [removing, setRemoving] = useState<Pair | null>(null)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  async function disconnect(p: Pair) {
    setBusy(p.address)
    setError('')
    try {
      await pairing.links.remove(p.address)
      toast('ok', t('Disconnected'))
      onChanged()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy('')
    }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <UsersRound aria-hidden /> {t('Member bot')}
          </h2>
          <p className="lead">{t('The member bot makes a named invite link for each button on each bot and counts the joins, so you see which bot brought whom.')}</p>
        </div>
      </div>
      {members.length === 0 && (
        <Empty title={t('No member bot is connected')} icon={UsersRound}>
          <p className="muted small">{t('Connect it from the member bot’s own panel: open “Connected bots” there and connect this bot. Until then buttons work, but joins are not counted per bot.')}</p>
        </Empty>
      )}
      {members.map((m) => {
        const problem = m.last_error ? linkProblem(m.last_error) : ''
        const ok = m.connected && !problem
        return (
          <div key={m.address} className="member-row">
            <span className={'row-ico ' + (ok ? 'ok' : 'warn')} aria-hidden>
              {ok ? <CheckCircle2 /> : <AlertTriangle />}
            </span>
            <div className="grow">
              <div className="title">{m.username ? <bdi dir="ltr">@{m.username}</bdi> : m.label || t('Member bot')}</div>
              <div className="meta">
                <span>{t('Last contact')}: {when(m.last_seen_at)}</span>
                {problem && <span className="pill warn">{t(problem)}</span>}
              </div>
            </div>
            <button type="button" className="danger icon" title={t('Disconnect')} aria-label={t('Disconnect')} disabled={busy === m.address} onClick={() => setRemoving(m)}>
              {busy === m.address ? <Loader2 className="spin" /> : <Unplug />}
            </button>
          </div>
        )
      })}
      {error && <Notice kind="error">{t(error)}</Notice>}
      <Confirm
        open={removing !== null}
        title={t('Disconnect the member bot?')}
        body={t('Buttons keep working with their plain links, but joins are no longer counted per bot.')}
        confirmLabel={t('Disconnect')}
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          const m = removing
          setRemoving(null)
          if (m) void disconnect(m)
        }}
      />
    </section>
  )
}
