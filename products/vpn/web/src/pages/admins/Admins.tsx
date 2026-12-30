import { useState } from 'react'
import { Loader2, UserPlus } from 'lucide-react'
import { api, type Admin, type Perms } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { AdminRow, PERMS } from './AdminRow'

// A new admin starts with the two things that cannot do harm.
const START: Perms = { panels: false, catalog: false, users: false, payments: false, stats: true, settings: false, admins: false }

export function AdminsPage() {
  const { t } = useT()
  const me = useMe()
  const [list, reload, set] = useLoad(() => api.admins(), [])
  const grantable = (k: keyof Perms) => me.owner || !!me.perms[k]
  const items = list.state === 'ok' ? list.data : []
  const replace = (a: Admin) => set(items.map((x) => (x.telegram_id === a.telegram_id ? a : x)))

  return (
    <div className="page-stack">
      <PageHead title={t('Admins')} sub={t('Each admin can only give what they hold. The owner has everything and cannot be removed.')} />
      <AddAdmin grantable={grantable} onAdded={(a) => set([...items, a])} />
      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && items.length === 0 && <Empty title={t('No admins')} />}
      {items.map((a) => (
        <AdminRow key={a.telegram_id} admin={a} self={a.telegram_id === me.telegram_id} grantable={grantable} onChange={replace} onRemoved={(id) => set(items.filter((x) => x.telegram_id !== id))} />
      ))}
    </div>
  )
}

function AddAdmin({ grantable, onAdded }: { grantable: (k: keyof Perms) => boolean; onAdded: (a: Admin) => void }) {
  const { t } = useT()
  const [id, setId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function add() {
    setBusy(true)
    setError('')
    try {
      const start = Object.fromEntries(PERMS.map((p) => [p.key, START[p.key] && grantable(p.key)])) as Perms
      onAdded((await api.addAdmin(Number(id), start)).admin)
      setId('')
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <UserPlus aria-hidden /> {t('New admin')}
          </h2>
          <p className="lead">{t('The Telegram number, not a username. A new admin starts with the numbers only; you give the rest below.')}</p>
        </div>
      </div>
      <form className="add-admin" onSubmit={(e) => { e.preventDefault(); if (id) void add() }}>
        <input className="ltr" placeholder={t('Telegram number')} aria-label={t('Telegram number')} inputMode="numeric" autoComplete="off" value={id} disabled={busy} onChange={(e) => setId(e.target.value.replace(/\D/g, ''))} />
        <button type="submit" disabled={busy || !id}>
          {busy ? <Loader2 className="spin" /> : <UserPlus />} {t('Add')}
        </button>
      </form>
      {error && <Notice kind="error">{t(error)}</Notice>}
    </section>
  )
}
