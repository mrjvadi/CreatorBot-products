import { useState } from 'react'
import { Crown, Plus, Save, Trash2, User, UserPlus, Users } from 'lucide-react'
import { api, type Admin, type Perms } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton, Switch, useToast } from '@kit/ui'

// Labels and hints are dictionary keys; they go through t() where rendered.
const PERMS: { key: keyof Perms; label: string; hint: string }[] = [
  { key: 'codes', label: 'Codes', hint: 'Create, edit and delete codes' },
  { key: 'settings', label: 'Settings', hint: 'Welcome and ad slots' },
  { key: 'admins', label: 'Admins', hint: 'Add and remove admins' },
  { key: 'users', label: 'Users', hint: 'Ban/unban and message one person' },
  { key: 'broadcast', label: 'Broadcast message', hint: 'Send to all users' },
]

export function AdminsPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [list, reload, setList] = useLoad(() => api.admins(), [])
  const [newID, setNewID] = useState('')
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState<Admin | null>(null)

  if (list.state === 'loading') return <Skeleton rows={5} />
  if (list.state === 'error') return <Notice kind="error" retry={reload}>{t(list.error)}</Notice>

  async function run(op: () => Promise<Admin[] | void>, ok: string) {
    setBusy(true)
    try {
      const r = await op()
      setList(r ?? (await api.admins()))
      toast('ok', ok)
      return true
    } catch (e) {
      toast('error', t(describe(e)))
      return false
    } finally {
      setBusy(false)
    }
  }

  const grantable = (k: keyof Perms) => me.owner || me.perms[k]
  const admins = list.data

  return (
    <div className="page-stack">
      <PageHead title={t('Admins')} sub={t('Each admin can only grant what they hold. The owner has everything and cannot be removed.')}>
        <span className="pill accent">{t('{n} admins', { n: n(admins.length) })}</span>
      </PageHead>

      <section className="card">
        <div className="card-head">
          <div>
            <h2>
              <UserPlus /> {t('New admin')}
            </h2>
            <p className="lead">{t('The numeric Telegram id, not a username. A new admin starts with “Codes” only; adjust afterwards.')}</p>
          </div>
        </div>
        <div className="row ad-new">
          <input className="ltr" aria-label={t('telegram id')} placeholder={t('telegram id')} inputMode="numeric" value={newID} onChange={(e) => setNewID(e.target.value.replace(/\D/g, ''))} />
          <button
            type="button"
            disabled={busy || !newID}
            onClick={async () => {
              const ok = await run(() => api.saveAdmin(Number(newID), { codes: true, settings: false, admins: false, users: false, broadcast: false, stats: true }), t('Added'))
              if (ok) setNewID('')
            }}
          >
            <Plus /> {t('Add')}
          </button>
        </div>
      </section>

      {admins.length === 0 ? (
        <Empty title={t('No admins')} icon={Users} />
      ) : (
        admins.map((a) => (
          <AdminRow
            key={a.telegram_id}
            a={a}
            self={a.telegram_id === me.telegram_id}
            busy={busy}
            grantable={grantable}
            onSave={(perms) => run(() => api.saveAdmin(a.telegram_id, perms), t('Saved'))}
            onRemove={() => setRemoving(a)}
          />
        ))
      )}

      <Confirm
        open={removing !== null}
        title={t('Remove admin {id}', { id: removing?.telegram_id ?? '' })}
        body={t('Their access to the bot and the panel is removed.')}
        confirmLabel={t('Remove')}
        onConfirm={() => {
          const a = removing
          setRemoving(null)
          if (a) run(() => api.removeAdmin(a.telegram_id), t('Deleted'))
        }}
        onClose={() => setRemoving(null)}
      />
    </div>
  )
}

function AdminRow({
  a,
  self,
  busy,
  grantable,
  onSave,
  onRemove,
}: {
  a: Admin
  self: boolean
  busy: boolean
  grantable: (k: keyof Perms) => boolean
  onSave: (p: Perms) => void
  onRemove: () => void
}) {
  const { t } = useT()
  const [perms, setPerms] = useState<Perms>(a.perms)
  const dirty = PERMS.some((p) => perms[p.key] !== a.perms[p.key])
  return (
    <section className={'card ad-card' + (a.owner ? ' is-owner' : '')}>
      <div className="card-head">
        <div className="ad-who">
          <span className={'row-ico' + (a.owner ? ' violet' : '')} aria-hidden>
            {a.owner ? <Crown /> : <User />}
          </span>
          <div>
            <code className="ltr ad-id">{a.telegram_id}</code>
            <div className="ad-badges">
              {a.owner && <span className="pill violet">{t('Owner')}</span>}
              {self && <span className="pill accent">{t('You')}</span>}
            </div>
          </div>
        </div>
        {!a.owner && (
          <div className="btn-row">
            <button type="button" className={dirty ? '' : 'secondary'} disabled={!dirty || busy} onClick={() => onSave(perms)}>
              <Save /> {t('Save')}
            </button>
            <button type="button" className="danger icon" disabled={busy} onClick={onRemove} title={t('Delete')} aria-label={t('Delete')}>
              <Trash2 />
            </button>
          </div>
        )}
      </div>
      <div className="rows">
        {PERMS.map((p) => (
          <Switch
            key={p.key}
            label={t(p.label)}
            hint={t(p.hint)}
            checked={a.owner ? true : perms[p.key]}
            disabled={a.owner || busy || !grantable(p.key)}
            onChange={(v) => setPerms((s) => ({ ...s, [p.key]: v }))}
          />
        ))}
      </div>
    </section>
  )
}
