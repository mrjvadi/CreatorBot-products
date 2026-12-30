// Card to card: the number and the exact amount to copy, then the receipt picture.

import { useEffect, useRef, useState } from 'react'
import { ImagePlus, Send } from 'lucide-react'
import { dateTime } from '@kit/miniapp/format'
import { useAction } from '@kit/miniapp/resource'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card as Panel, CopyButton } from '@kit/miniapp/ui'
import type { Card, Order } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'
import { checkReceipt, groupCard } from '../lib/receipt'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { ActionBar } from './Page'

export function CardPayment({ card, onSent, onOther, onFailed }: { card: Card; onSent: (o: Order) => void; onOther: () => void; onFailed: () => void }) {
  const { t, lang } = useT()
  const { money } = useFormat()
  return (
    <>
      <Panel title={t('card.title')}>
        <div className="card-number">
          <strong dir="ltr">{groupCard(card.number)}</strong>
          <CopyButton compact text={card.number} label={t('card.copy_number')} done={t('copied')} />
        </div>
        <p className="m-hint">{[card.holder, card.bank].filter(Boolean).join(' · ')}</p>
        <div className="card-amount">
          <span>
            <span className="m-hint block">{t('card.amount')}</span>
            <strong className="amount">{money(card.amount, card.currency)}</strong>
          </span>
          <CopyButton compact text={String(card.amount)} label={t('card.copy_amount')} done={t('copied')} />
        </div>
      </Panel>
      {card.deadline && <Alert tone="warn">{t('card.deadline', { when: dateTime(card.deadline, lang) })}</Alert>}
      <p className="m-hint pad">{t('card.steps')}</p>
      <Receipt paymentId={card.payment_id} onSent={onSent} onFailed={onFailed} />
      <Button variant="quiet" onClick={onOther}>{t('card.other')}</Button>
    </>
  )
}

function Receipt({ paymentId, onSent, onFailed }: { paymentId: number; onSent: (o: Order) => void; onFailed: () => void }) {
  const { api } = useApp()
  const { t } = useT()
  const text = useErrorText()
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState('')
  const [problem, setProblem] = useState<'bad_type' | 'too_large' | null>(null)
  useEffect(() => {
    if (!file) return setPreview('')
    const url = URL.createObjectURL(file)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [file])
  const send = useAction(async (picture: File) => {
    try {
      const { order } = await api.receipt(paymentId, picture)
      haptic('success')
      onSent(order)
    } catch (e) {
      // The picture may have arrived with its answer lost.
      onFailed()
      throw e
    }
  })
  function pick(f: File | undefined) {
    if (!f) return
    send.clear()
    const bad = checkReceipt(f)
    setProblem(bad)
    setFile(bad ? null : f)
  }
  return (
    <>
      <input ref={input} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { pick(e.target.files?.[0]); e.target.value = '' }} />
      {preview && <img className="receipt" src={preview} alt={t('receipt.preview')} />}
      {problem && <Alert>{t(`receipt.${problem}`)}</Alert>}
      {send.error && <Alert>{text(send.error)}</Alert>}
      {file && <Button variant="quiet" icon={ImagePlus} onClick={() => input.current?.click()}>{t('receipt.change')}</Button>}
      <ActionBar>
        {file ? (
          <Button wide icon={Send} busy={send.pending} onClick={() => void send.run(file)}>{t('receipt.send')}</Button>
        ) : (
          <Button wide icon={ImagePlus} onClick={() => input.current?.click()}>{t('receipt.pick')}</Button>
        )}
      </ActionBar>
    </>
  )
}
