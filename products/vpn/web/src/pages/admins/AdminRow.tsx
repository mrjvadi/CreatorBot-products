import { useState } from 'react'
import { Trash2, UserRound } from 'lucide-react'
import { api, type Admin, type Perms } from '../../api'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { Confirm, Notice, Switch } from '@kit/ui'

export const PERMS: { key: Exclude<keyof Perms, 'read_only'>; label: string; hint: string }[] = [
  { key: 'stats', label: 'Dashboard and audit log', hint: 'The numbers, the health of panels and the log' },
  { key: 'users', label: 'Users and services', hint: 'See customers and services, block a customer' },
  { key: 'payments', label: 'Payments and wallets', hint: 'Approve receipts, see orders, change a wallet' },
  { key: 'catalog', label: 'Catalog', hint: 'Locations, categories and products' },
  { key: 'panels', label: 'Panels', hint: 'Add panels and paste manual stock' },
  { key: 'settings', label: 'Settings', hint: 'Card, prices, texts and reminders' },
  { key: 'admins', label: 'Admins', hint: 'Add, change and remove other admins' },
]

type Props = { admin: Admin; self: boolean; grantable: (k: keyof Perms) => boolean; onChange: (a: Admin) => void; onRemoved: (id: number) => void }

/** One admin: a full-width switch per permission, saved at once, with the server's refusal in words. */
export function AdminRow({ admin: a, self, grantable, onChange, onRemoved }: Props) {
  const { t } = useT()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState(false)
  const fixed = a.owner

  async function run(op: () => Promise<void>) {
    setBusy(true)
    setError('')
    try {
      await op()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card admin-block">
      <header className="admin-head">
        <span className="row-ico" aria-hidden>
          <UserRound />
        </span>
        <div className="grow">
          <code dir="ltr">{a.telegram_id}</code>
          <div className="meta">
            {a.owner && <span className="badge">{t('Owner')}</span>}
            {self && <span className="badge">{t('You')}</span>}
          </div>
        </div>
        {!fixed && !self && (
          <button type="button" className="danger icon" disabled={busy} title={t('Remove')} aria-label={t('Remove')} onClick={() => setRemoving(true)}>
            <Trash2 />
          </button>
        )}
      </header>
      {!fixed && (
        <Switch
          label={t('View only')}
          hint={t('Sees the pages below and changes nothing')}
          checked={!!a.perms.read_only}
          disabled={busy || self}
          onChange={(v) => run(async () => onChange((await api.patchAdmin(a.telegram_id, { read_only: v })).admin))}
        />
      )}
      <div className="perm-grid">
        {PERMS.map((p) => (
          <Switch
            key={p.key}
            label={t(p.label)}
            hint={t(p.hint)}
            checked={!!a.perms[p.key]}
            disabled={fixed || busy || !grantable(p.key)}
            onChange={(v) => run(async () => onChange((await api.patchAdmin(a.telegram_id, { [p.key]: v })).admin))}
          />
        ))}
      </div>
      {error && <Notice kind="error">{t(error)}</Notice>}
      <Confirm
        open={removing}
        title={t('Remove admin {id}', { id: a.telegram_id })}
        body={t('Their access to the panel is removed.')}
        confirmLabel={t('Remove')}
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          setRemoving(false)
          void run(async () => {
            await api.removeAdmin(a.telegram_id)
            onRemoved(a.telegram_id)
          })
        }}
      />
    </section>
  )
}
