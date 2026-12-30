import { useState } from 'react'
import { KeyRound, Plus, Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { describe, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { useMe } from '../../App'
import { ops, type ApiToken } from '../../opsApi'
import { PERMS } from '../admins/AdminRow'
import { Guide } from './Guide'
import { NewTokenDialog } from './NewTokenDialog'

export const scopeLabel = (s: string) => PERMS.find((p) => p.key === s)?.label ?? s

export function TokensPage() {
  const { t } = useT()
  const me = useMe()
  const readOnly = !!me.perms.read_only
  const [info, reload] = useLoad(() => ops.tokens(), [])
  const [creating, setCreating] = useState(false)
  return (
    <div className="page-stack">
      <PageHead title={t('API tokens')}>
        <button type="button" disabled={readOnly || info.state !== 'ok'} onClick={() => setCreating(true)}><Plus aria-hidden /> {t('New token')}</button>
      </PageHead>
      {info.state === 'loading' && <Skeleton rows={4} />}
      {info.state === 'error' && <Notice kind="error" retry={reload}>{t(info.error)}</Notice>}
      {info.state === 'ok' && (
        <>
          {!info.data.base_url && <Notice kind="warn">{t('The public API is not switched on for this server, so tokens cannot be used from outside yet.')}</Notice>}
          {info.data.items.length === 0 ? <Empty title={t('No token yet')} /> : (
            <section className="card">
              <div className="list flush">
                {info.data.items.map((x) => <TokenRow key={x.id} token={x} readOnly={readOnly} onRevoked={reload} />)}
              </div>
            </section>
          )}
          <Guide info={info.data} />
          <NewTokenDialog open={creating} scopes={info.data.scopes} onClose={() => { setCreating(false); reload() }} />
        </>
      )}
    </div>
  )
}

function TokenRow({ token: x, readOnly, onRevoked }: { token: ApiToken; readOnly: boolean; onRevoked: () => void }) {
  const { t } = useT()
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState('')
  const expired = !!x.expires_at && new Date(x.expires_at) <= new Date()
  async function revoke() {
    setAsking(false)
    try {
      await ops.revokeToken(x.id)
      onRevoked()
    } catch (e) {
      setError(describe(e))
    }
  }
  return (
    <div className="list-item">
      <span className="row-ico" aria-hidden><KeyRound /></span>
      <div className="grow">
        <div className="title">{x.name} <code dir="ltr">{x.prefix}…</code></div>
        <div className="meta">
          {expired && <span className="pill off">{t('Expired')}</span>}
          <span className="pill">{x.read_only ? t('View only') : t('Read and write')}</span>
          <span>{x.perms.map((p) => t(scopeLabel(p))).join(t(', '))}</span>
          <span>{x.expires_at ? t('Until {v}', { v: when(x.expires_at) }) : t('No expiry')}</span>
          <span>{x.last_used_at ? t('Last used {v}', { v: when(x.last_used_at) }) : t('Never used')}</span>
        </div>
        {error && <Notice kind="error">{t(error)}</Notice>}
      </div>
      <button type="button" className="danger icon" disabled={readOnly} title={t('Revoke')} aria-label={t('Revoke')} onClick={() => setAsking(true)}><Trash2 /></button>
      <Confirm open={asking} title={t('Revoke «{name}»', { name: x.name })} body={t('Whatever uses this token stops working at once.')} confirmLabel={t('Revoke')} onClose={() => setAsking(false)} onConfirm={() => void revoke()} />
    </div>
  )
}
