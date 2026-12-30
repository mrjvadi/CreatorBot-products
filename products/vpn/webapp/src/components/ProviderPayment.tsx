// Paying through a provider: «I have paid» after its page, or a wallet
// address with the transaction hash sent back.

import { useState } from 'react'
import { RefreshCw, Send } from 'lucide-react'
import { useAction } from '@kit/miniapp/resource'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card as Panel, CopyButton } from '@kit/miniapp/ui'
import type { Address, Order } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { ActionBar } from './Page'

/** Asks the provider about the order's open payment. */
export function CheckPaid({ paymentId, onChange }: { paymentId: number; onChange: (o: Order) => void }) {
  const { api } = useApp()
  const { t } = useT()
  const text = useErrorText()
  const [unseen, setUnseen] = useState(false)
  const check = useAction(async () => {
    setUnseen(false)
    const { order } = await api.check(paymentId)
    if (order.status === 'pending') setUnseen(true)
    else haptic('success')
    onChange(order)
  })
  return (
    <>
      {unseen && <Alert tone="info">{t('pay.unseen')}</Alert>}
      {check.error && <Alert>{text(check.error)}</Alert>}
      <Button variant="secondary" icon={RefreshCw} busy={check.pending} onClick={() => void check.run()}>{t('pay.check')}</Button>
    </>
  )
}

export function AddressPayment({ to, onSent, onOther, onFailed }: { to: Address; onSent: (o: Order) => void; onOther: () => void; onFailed: () => void }) {
  const { api } = useApp()
  const { t } = useT()
  const { money } = useFormat()
  const text = useErrorText()
  const [hash, setHash] = useState('')
  const send = useAction(async (value: string) => {
    try {
      const { order } = await api.hash(to.payment_id, value)
      haptic('success')
      onSent(order)
    } catch (e) {
      // The hash may have arrived with its answer lost.
      onFailed()
      throw e
    }
  })
  return (
    <>
      <Panel title={to.method}>
        <div className="card-number">
          <span className="address" dir="ltr">{to.address}</span>
          <CopyButton compact text={to.address} label={t('address.copy')} done={t('copied')} />
        </div>
        <div className="card-amount">
          <span>
            <span className="m-hint block">{t('card.amount')}</span>
            <strong className="amount">{money(to.amount, to.currency)}</strong>
          </span>
          <CopyButton compact text={String(to.amount)} label={t('card.copy_amount')} done={t('copied')} />
        </div>
      </Panel>
      <p className="m-hint pad">{t('address.steps')}</p>
      <div className="pad">
        <label className="m-hint block" htmlFor="tx-hash">{t('address.hash')}</label>
        <input id="tx-hash" className="m-input" dir="ltr" autoComplete="off" autoCapitalize="off" spellCheck={false} maxLength={128} value={hash} onChange={(e) => setHash(e.target.value)} />
      </div>
      {send.error && <Alert>{text(send.error)}</Alert>}
      <Button variant="quiet" onClick={onOther}>{t('card.other')}</Button>
      <ActionBar>
        <Button wide icon={Send} busy={send.pending} disabled={!hash.trim()} onClick={() => void send.run(hash.trim())}>{t('address.send')}</Button>
      </ActionBar>
    </>
  )
}
