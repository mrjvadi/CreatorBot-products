import { useEffect, useState } from 'react'
import { Check, ImageOff, X } from 'lucide-react'
import { api, type Payment } from '../../api'
import { useT } from '@kit/i18n'
import { n, when } from '@kit/lib'
import { Chip, Confirm, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { LoadMore, SearchBox, StatusPill, useAction } from '../../components/bits'
import { Modal } from '../../components/Modal'
import { handle, money } from '../../lib/fmt'
import { usePaged } from '../../lib/paged'
import { KIND_LABEL } from '../orders/kinds'

type View = 'waiting' | 'all' | 'approved' | 'rejected'
const METHOD: Record<string, string> = { wallet: 'Wallet', card: 'Card to card', stars: 'Telegram Stars', gateway: 'Online gateway' }

export function PaymentsPage() {
  const { t } = useT()
  const [view, setView] = useState<View>('waiting')
  const [waiting, setWaiting] = useState<number | null>(null)
  const [query, setQuery] = useState('')
  const [code, setCode] = useState('')
  useEffect(() => {
    const id = setTimeout(() => setCode(query.trim()), 300)
    return () => clearTimeout(id)
  }, [query])
  const list = usePaged(async (cursor) => {
    // a code names one payment, whatever its state
    const r = code
      ? await api.payments('', false, code, cursor)
      : await api.payments(view === 'waiting' ? 'pending' : view === 'all' ? '' : view, view === 'waiting', '', cursor)
    setWaiting(r.waiting)
    return r
  }, [view, code])
  const [deciding, setDeciding] = useState<{ p: Payment; approve: boolean } | null>(null)
  const [photo, setPhoto] = useState<Payment | null>(null)
  const [run, busy, error] = useAction()

  const show = (v: View) => { setView(v); setQuery(''); setCode('') }

  const decide = (p: Payment, approve: boolean) =>
    run(async () => {
      const r = await api.decide(p.id, approve)
      list.patch((x) => (x.id === p.id ? r.payment : x))
      if (view === 'waiting' && !code) list.reload()
    })

  return (
    <div className="page-stack">
      <PageHead title={t('Payments')} sub={t('Card-to-card receipts wait here. Approving pays the order and delivers it at once.')} />
      <div className="toolbar">
        <SearchBox value={query} onChange={setQuery} placeholder={t('Find by tracking code')} />
      </div>
      <div className="chips" role="group" aria-label={t('View')}>
        <Chip pressed={!code && view === 'waiting'} count={waiting ?? undefined} onClick={() => show('waiting')}>{t('Waiting')}</Chip>
        <Chip pressed={!code && view === 'all'} onClick={() => show('all')}>{t('All')}</Chip>
        <Chip pressed={!code && view === 'approved'} onClick={() => show('approved')}>{t('Approved')}</Chip>
        <Chip pressed={!code && view === 'rejected'} onClick={() => show('rejected')}>{t('Rejected')}</Chip>
      </div>
      {list.error && <Notice kind="error" retry={list.reload}>{t(list.error)}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {list.loading && list.items.length === 0 && <Skeleton rows={4} />}
      {!list.loading && !list.error && list.items.length === 0 && <Empty title={code ? t('No payment has this tracking code') : view === 'waiting' ? t('No receipt is waiting') : t('No payment found')} />}
      {list.items.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {list.items.map((p) => (
              <div key={p.id} className="list-item payment-row">
                {p.has_receipt ? (
                  <button type="button" className="thumb" onClick={() => setPhoto(p)} aria-label={t('Open the receipt')}>
                    <img src={`api/payments/${p.id}/receipt`} alt="" loading="lazy" width={56} height={56} />
                  </button>
                ) : (
                  <span className="thumb none" aria-hidden><ImageOff /></span>
                )}
                <div className="grow">
                  <div className="title"><b>{money(p.amount_minor, p.currency, t)}</b> <span className="muted">· {t(METHOD[p.method] ?? p.method)}{p.method === 'stars' && ' ' + n(p.stars)}</span></div>
                  <div className="meta">
                    <code dir="ltr" title={t('Tracking code')}>{p.code}</code>
                    <span>{t(KIND_LABEL[p.order_kind] ?? p.order_kind)}</span>
                    <a href={'#/users/' + p.user_id}>{handle(p.user_name || p.user_id)}</a>
                    <span>{when(p.created_at)}</span>
                  </div>
                </div>
                {p.status === 'pending' && p.has_receipt ? (
                  <div className="row-actions decide">
                    <button type="button" disabled={busy} onClick={() => setDeciding({ p, approve: true })}><Check /> {t('Approve')}</button>
                    <button type="button" className="danger outline" disabled={busy} onClick={() => setDeciding({ p, approve: false })}><X /> {t('Reject')}</button>
                  </div>
                ) : (
                  <StatusPill status={p.status} />
                )}
              </div>
            ))}
          </div>
        </section>
      )}
      <LoadMore more={list.more} loading={list.loading} onClick={list.loadMore} />
      <Confirm
        open={deciding !== null}
        title={deciding?.approve ? t('Approve this payment?') : t('Reject this payment?')}
        body={deciding ? (deciding.approve ? t('{amount} is accepted and the customer gets the service right away.', { amount: money(deciding.p.amount_minor, deciding.p.currency, t) }) : t('The customer is told the receipt was refused. Nothing is charged.')) : ''}
        confirmLabel={deciding?.approve ? t('Approve') : t('Reject')}
        onClose={() => setDeciding(null)}
        onConfirm={() => { const d = deciding; setDeciding(null); if (d) void decide(d.p, d.approve) }}
      />
      <Modal open={photo !== null} title={t('Receipt')} onClose={() => setPhoto(null)} wide>
        {photo && <img className="receipt-big" src={`api/payments/${photo.id}/receipt`} alt={t('Receipt')} />}
      </Modal>
    </div>
  )
}
