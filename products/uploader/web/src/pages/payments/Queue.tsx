// The payments list is the shared one; this bot adds the two ways of giving a
// paid order's money back.
import { useState } from 'react'
import { RotateCcw } from 'lucide-react'
import { PaymentsPage, type Payment } from '@kit/payments'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { Confirm, useToast } from '@kit/ui'
import { call } from '../../api/core'
import { paymentsApi } from '../../api/payments'
import { walletApi } from '../../api/wallet'
import { usePayPerms } from './Shared'

const receiptSrc = (p: Payment) => `api/payments/${p.id}/receipt`

export function Queue() {
  const perms = usePayPerms()
  return (
    <PaymentsPage call={call} perms={perms} receiptSrc={receiptSrc} extra={(p, changed) => (perms.review ? <Refunds key={p.id} payment={p} changed={changed} /> : null)} />
  )
}

type Way = 'stars' | 'wallet'

function Refunds({ payment: p, changed }: { payment: Payment; changed: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const [asking, setAsking] = useState<Way | null>(null)
  const [busy, setBusy] = useState(false)
  if (p.state !== 'paid') return null
  const toWallet = !p.order.startsWith('topup|')
  const stars = p.kind === 'stars'
  if (!toWallet && !stars) return null

  async function run(way: Way) {
    setAsking(null)
    setBusy(true)
    try {
      const r = way === 'wallet' ? await walletApi.refundToWallet(p.id) : await paymentsApi.refundStars(p.id)
      toast('ok', r.changed ? t('Done') : t('Already decided'))
      changed()
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="pay-actions">
      {toWallet && (
        <button type="button" className="secondary" disabled={busy} onClick={() => setAsking('wallet')}>
          <RotateCcw aria-hidden /> {t('Refund to account')}
        </button>
      )}
      {stars && (
        <button type="button" className="secondary" disabled={busy} onClick={() => setAsking('stars')}>
          <RotateCcw aria-hidden /> {t('Refund stars')}
        </button>
      )}
      <Confirm
        open={asking !== null}
        title={t('Refund this payment?')}
        body={asking === 'stars' ? t('The stars go back to the user and their access ends.') : t('The amount goes into the user’s account balance and their access ends.')}
        confirmLabel={asking === 'stars' ? t('Refund stars') : t('Refund to account')}
        onConfirm={() => asking && void run(asking)}
        onClose={() => setAsking(null)}
      />
    </div>
  )
}
