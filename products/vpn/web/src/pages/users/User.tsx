import { useState } from 'react'
import { Ban, CheckCircle2, Gift, Wallet } from 'lucide-react'
import { api, type Ledger } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { useAction } from '../../components/bits'
import { ServiceRows } from '../services/ServiceRows'
import { handle, money, unit } from '../../lib/fmt'
import { AdjustForm } from './AdjustForm'
import { GrantForm } from './GrantForm'

const REASON: Record<string, string> = {
  topup: 'Top-up', purchase: 'Purchase', refund: 'Refund', admin_adjust: 'Manual change',
  referral_reward: 'Invitation reward', referral_reversal: 'Invitation reward taken back',
}

export function UserPage({ id }: { id: number }) {
  const { t } = useT()
  const me = useMe()
  const [d, reload] = useLoad(() => api.user(id), [id])
  const [adjust, setAdjust] = useState(false)
  const [block, setBlock] = useState(false)
  const [grant, setGrant] = useState(false)
  const [run, , error] = useAction()
  if (d.state === 'loading') return <Skeleton rows={6} />
  if (d.state === 'error') return <Notice kind="error" retry={reload}>{t(d.error)}</Notice>
  const { user, balances, ledger, services } = d.data
  const cur = Object.keys(balances)
  return (
    <div className="page-stack">
      <PageHead title={user.username ? handle(user.username) : t('User {id}', { id: user.telegram_id })} sub={<bdi dir="ltr">{user.telegram_id}</bdi>} back={{ to: '/users', label: t('Users') }}>
        {me.perms.payments && <button type="button" onClick={() => setAdjust(true)}><Wallet /> {t('Change wallet')}</button>}
        <button type="button" className="secondary" onClick={() => setGrant(true)}><Gift /> {t('Give a service')}</button>
        <button type="button" className={user.blocked ? 'secondary' : 'danger outline'} onClick={() => (user.blocked ? void run(async () => { await api.setBlocked(id, false); reload() }) : setBlock(true))}>
          {user.blocked ? <CheckCircle2 /> : <Ban />} {user.blocked ? t('Unblock') : t('Block')}
        </button>
      </PageHead>
      {error && <Notice kind="error">{t(error)}</Notice>}
      <p className="member-facts">
        <span>{t('Joined {when}', { when: when(user.joined_at) })}</span>
        <span>{user.last_seen_at ? t('Last visit {when}', { when: when(user.last_seen_at) }) : t('Last visit not recorded')}</span>
        {user.invited_by > 0 && <span>{t('Invited by')} <a href={`#/users/${user.invited_by}`}>{handle(user.inviter_name || user.invited_by)}</a></span>}
        {user.bot_blocked && <span className="pill off">{t('Blocked the bot')}</span>}
      </p>
      {user.blocked && <Notice kind="warn">{t('This user is blocked and cannot buy or use the bot.')}</Notice>}
      <div className="cols">
        <section className="card">
          <div className="card-head"><h2>{t('Wallet')}</h2></div>
          {cur.length === 0 ? <p className="muted">{t('The wallet is empty.')}</p> : (
            <div className="kv-row">
              {cur.map((c) => <div key={c} className="kv"><span className="muted small">{unit(c, t)}</span><b>{n(balances[c] ?? 0)}</b></div>)}
            </div>
          )}
        </section>
        <section className="card pad-0">
          <div className="card-head pad"><h2>{t('Latest wallet changes')}</h2></div>
          {ledger.length === 0 ? <p className="muted pad">{t('Nothing yet.')}</p> : <div className="list">{ledger.map((l) => <LedgerRow key={l.id} l={l} />)}</div>}
        </section>
      </div>
      <section className="card pad-0">
        <div className="card-head pad"><h2>{t('Services')} <span className="badge">{n(services.length)}</span></h2></div>
        {services.length === 0 ? <Empty title={t('No service yet')} /> : <ServiceRows items={services} showUser={false} />}
      </section>
      <GrantForm open={grant} id={id} onClose={() => setGrant(false)} />
      <AdjustForm open={adjust} id={id} currencies={cur} onClose={() => setAdjust(false)} onDone={() => { setAdjust(false); reload() }} />
      <Confirm open={block} title={t('Block this user?')} body={t('They can no longer use the bot. Their services keep running until they expire.')} confirmLabel={t('Block')} onClose={() => setBlock(false)}
        onConfirm={() => { setBlock(false); void run(async () => { await api.setBlocked(id, true); reload() }) }} />
    </div>
  )
}

function LedgerRow({ l }: { l: Ledger }) {
  const { t } = useT()
  return (
    <div className="list-item">
      <div className="grow">
        <div className="title">{t(REASON[l.reason] ?? l.reason)}</div>
        <div className="meta"><span>{when(l.at)}</span>{l.note && <span className="note">{l.note}</span>}</div>
      </div>
      <div className="row-end">
        <b className={'num delta ' + (l.delta > 0 ? 'plus' : 'minus')} dir="ltr">{(l.delta > 0 ? '+' : '') + n(l.delta)}</b>
        <div className="muted small">{t('Balance {n}', { n: money(l.balance_after, l.currency, t) })}</div>
      </div>
    </div>
  )
}

