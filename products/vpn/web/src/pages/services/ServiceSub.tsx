// The sub of one service (its own or its product's) and its account on each panel.
import { useT } from '@kit/i18n'
import { Field, Notice, useToast } from '@kit/ui'
import { useAction } from '../../components/bits'
import { gb } from '../../lib/fmt'
import { subsApi, type AccountState, type ServiceSub } from '../subs/api'

const STATE: Record<AccountState, [tone: string, label: string]> = {
  ok: ['ok', 'Working'], pending: ['warn', 'Being made'], off: ['', 'Switched off'], error: ['off', 'Failed, will retry'],
}

// health.Class codes, plus what a panel cannot do at all.
const WHY: Record<string, string> = { auth: 'Login refused', unavailable: 'No answer', rejected: 'Request refused', out_of_stock: 'No ready config left', outgoing: 'The outgoing server does not answer', unsupported: 'This panel cannot do that', other: 'Unexpected answer' }

export function ServiceSubCard({ id, sub, removed, onChanged }: { id: number; sub: ServiceSub; removed: boolean; onChanged: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const [run, busy, error] = useAction()
  if (sub.options.length === 0 && sub.accounts.length === 0) return null
  const choose = (v: string) => run(async () => {
    await subsApi.setForService(id, v === '' ? null : Number(v))
    toast('ok', t('Done'))
    onChanged()
  })
  return (
    <section className="card">
      <div className="card-head"><h2>{t('Sub group')}</h2></div>
      <Field label={t('Configs of this service')} hint={t('The customer’s link stays the same.')}>
        <select value={sub.choice ?? ''} disabled={busy || removed} onChange={(e) => void choose(e.target.value)}>
          <option value="">{t('As its product says')}</option>
          {sub.options.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
        </select>
      </Field>
      {error && <Notice kind="error">{t(error)}</Notice>}
      {sub.accounts.length > 0 && (
        <div className="list flush">
          {sub.accounts.map((a) => (
            <div key={a.panel_id} className="list-item">
              <div className="grow">
                <div className="title">{a.panel}</div>
                <div className="meta sub-meta"><bdi dir="ltr">{a.username}</bdi>{a.error && <span>{t(WHY[a.error] ?? a.error)}</span>}</div>
              </div>
              <span className="row-end">{gb(a.used_bytes, t)}</span>
              <span className={'pill ' + STATE[a.state][0]}>{t(STATE[a.state][1])}</span>
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
