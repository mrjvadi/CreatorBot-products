import { CheckCircle2, Circle } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { ops, type Setup } from '../../opsApi'

const STEPS: { key: keyof Setup['steps']; label: string; to: string }[] = [
  { key: 'panel', label: 'Connect a panel that answers', to: '/panels' },
  { key: 'location', label: 'Put a config in a location', to: '/configs' },
  { key: 'product', label: 'Add a product to sell', to: '/sales/plans' },
  { key: 'payment', label: 'Set a way to pay (card or Stars)', to: '/sales/payment' },
  { key: 'purchase', label: 'Buy once from your bot to test', to: '/orders' },
]

/** The first steps, computed by the server; gone once they are all done. */
export function SetupCard() {
  const { t } = useT()
  const [s] = useLoad(() => ops.setup(), [])
  if (s.state !== 'ok' || s.data.done) return null
  const left = STEPS.filter((x) => !s.data.steps[x.key]).length
  return (
    <section className="card">
      <div className="card-head">
        <h2>{t('Getting started')}</h2>
        <span className="muted small">{t('{n} steps left', { n: n(left) })}</span>
      </div>
      <ul className="setup-list">
        {STEPS.map((x) => {
          const done = s.data.steps[x.key]
          return (
            <li key={x.key} className={done ? 'done' : undefined}>
              {done ? <CheckCircle2 aria-label={t('Done')} /> : <Circle aria-hidden />}
              {done ? <span>{t(x.label)}</span> : <Link to={x.to}>{t(x.label)}</Link>}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
