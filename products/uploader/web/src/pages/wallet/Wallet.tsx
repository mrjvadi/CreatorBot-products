import { useState } from 'react'
import { MinusCircle, PlusCircle, Wallet as WalletIcon } from 'lucide-react'
import { walletApi, type LedgerRow } from '../../api/wallet'
import type { Currency } from '../../api/payments'
import { useT } from '@kit/i18n'
import { describe, n, useLoad, when } from '@kit/lib'
import { Empty, Field, Notice, PageHead, Skeleton, StatTile, useToast } from '@kit/ui'
import { amountText, currencyLabel } from '../payments/format'
import './wallet.css'

const CURRENCIES: Currency[] = ['IRT', 'TON', 'TRON', 'XTR']

// reasonLabel names why a balance changed. The keys are dictionary entries.
const reasonLabel = (r: LedgerRow['reason']) => ({ topup: 'Top-up', purchase: 'Purchase', refund: 'Refund', admin_adjust: 'Adjustment by an admin', reversal: 'Top-up reversed' })[r]

// WalletPage is one user's account: the balance per currency, the append-only
// ledger (newest first, paged) and the admin's raise / lower with a required
// note. Every row of the ledger is permanent; a mistake is fixed with a new row.
export function WalletPage({ user }: { user: number }) {
  const { t } = useT()
  const toast = useToast()
  const [data, reload] = useLoad(() => walletApi.get(user), [user])
  const [older, setOlder] = useState<LedgerRow[]>([])
  const [next, setNext] = useState<number | null>(null)
  const [currency, setCurrency] = useState<Currency>('IRT')
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [sign, setSign] = useState<'+' | '-'>('+')
  const [busy, setBusy] = useState(false)

  async function adjust() {
    setBusy(true)
    try {
      await walletApi.adjust(user, { currency, amount: (sign === '-' ? '-' : '') + amount.trim(), note: note.trim() })
      toast('ok', t('Balance updated'))
      setAmount('')
      setNote('')
      setOlder([])
      setNext(null)
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  async function more(cursor: number) {
    try {
      const r = await walletApi.get(user, cursor)
      setOlder((o) => [...o, ...r.ledger])
      setNext(r.next)
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }

  const head = <PageHead title={t('Account of {id}', { id: n(user) })} sub={t('Balance, every change in order, and a manual correction with a written reason.')} back={{ to: '/members', label: t('Members') }} />
  if (data.state === 'loading') return <div className="page-stack">{head}<Skeleton rows={4} /></div>
  if (data.state === 'error') return <div className="page-stack">{head}<Notice kind="error" retry={reload}>{t(data.error)}</Notice></div>
  const w = data.data
  const rows = [...w.ledger, ...older]
  const cursor = next ?? w.next

  return (
    <div className="page-stack">
      {head}
      <div className="wallet-tiles">
        {w.balances.length === 0 ? (
          <StatTile label={t('Balance')} value={amountText('0') + ' ' + currencyLabel('IRT', t)} icon={WalletIcon} />
        ) : (
          w.balances.map((b) => <StatTile key={b.currency} label={t('Balance')} value={amountText(b.amount) + ' ' + currencyLabel(b.currency, t)} icon={WalletIcon} />)
        )}
      </div>

      <section className="card wallet-adjust">
        <h2>{t('Correct the balance')}</h2>
        <div className="wallet-form">
          <div className="seg" role="group" aria-label={t('Raise or lower')}>
            <button type="button" className={sign === '+' ? 'on' : ''} aria-pressed={sign === '+'} onClick={() => setSign('+')}>
              <PlusCircle aria-hidden /> {t('Raise')}
            </button>
            <button type="button" className={sign === '-' ? 'on danger' : ''} aria-pressed={sign === '-'} onClick={() => setSign('-')}>
              <MinusCircle aria-hidden /> {t('Lower')}
            </button>
          </div>
          <Field label={t('Currency')}>
            <select value={currency} onChange={(e) => setCurrency(e.target.value as Currency)}>
              {CURRENCIES.map((c) => (
                <option key={c} value={c}>{currencyLabel(c, t)}</option>
              ))}
            </select>
          </Field>
          <Field label={t('Amount')}>
            <input value={amount} inputMode="decimal" dir="ltr" onChange={(e) => setAmount(e.target.value)} />
          </Field>
          <Field label={t('Reason (required)')} hint={t('Saved with your name on the ledger and in the audit log.')}>
            <input value={note} maxLength={300} onChange={(e) => setNote(e.target.value)} />
          </Field>
          <button type="button" disabled={busy || !amount.trim() || !note.trim()} onClick={adjust}>
            {t('Apply')}
          </button>
        </div>
      </section>

      <section className="card pad-0">
        <h2 className="wallet-title">{t('Ledger')}</h2>
        {rows.length === 0 ? (
          <Empty title={t('No changes yet')} icon={WalletIcon}>
            <p className="muted small">{t('A top-up, a purchase from the balance or a correction shows up here.')}</p>
          </Empty>
        ) : (
          <ul className="ledger">
            {rows.map((r) => {
              const neg = r.delta.startsWith('-')
              return (
                <li key={r.id} className="ledger-row">
                  <span className={'row-ico ' + (neg ? 'danger' : 'ok')} aria-hidden>
                    {neg ? <MinusCircle /> : <PlusCircle />}
                  </span>
                  <div className="grow">
                    <div className="ledger-title">{t(reasonLabel(r.reason))}</div>
                    <div className="pay-meta">
                      <span>{when(r.at)}</span>
                      {r.payment_id ? <span>#{n(r.payment_id)}</span> : null}
                      {r.actor ? <code>{r.actor}</code> : null}
                      {r.note && <bdi>{r.note}</bdi>}
                    </div>
                  </div>
                  <div className="ledger-amount">
                    <strong className={neg ? 'neg' : 'pos'}>
                      <bdi dir="ltr">
                        {neg ? '−' : '+'}
                        {amountText(neg ? r.delta.slice(1) : r.delta)}
                      </bdi>{' '}
                      {currencyLabel(r.currency, t)}
                    </strong>
                    <span className="muted small">{t('Balance {v}', { v: amountText(r.balance_after) })}</span>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
        {cursor > 0 && (
          <div className="wallet-more">
            <button type="button" className="secondary" onClick={() => more(cursor)}>
              {t('Older changes')}
            </button>
          </div>
        )}
      </section>
    </div>
  )
}
