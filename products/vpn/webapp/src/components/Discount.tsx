import { useState } from 'react'
import { TicketPercent } from 'lucide-react'
import { useAction } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card } from '@kit/miniapp/ui'
import type { Order } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'

export function Discount({ order }: { order: Order }) {
  const { api } = useApp()
  const { t } = useT()
  const { replace } = useRouter()
  const text = useErrorText()
  const [open, setOpen] = useState(false)
  const [code, setCode] = useState('')
  // A code gives back a new order; the screen moves to it.
  const apply = useAction(async () => {
    const { order: next } = await api.discount(order.id, code.trim())
    haptic('success')
    replace('order', { id: String(next.id) })
  })
  if (!open) return <Button variant="quiet" icon={TicketPercent} onClick={() => setOpen(true)}>{t('discount.have')}</Button>
  return (
    <Card>
      <form className="discount" onSubmit={(e) => { e.preventDefault(); if (code.trim()) void apply.run() }}>
        <label className="sr-only" htmlFor="code">{t('discount.label')}</label>
        <input id="code" className="m-input" dir="ltr" autoFocus autoComplete="off" autoCapitalize="characters" maxLength={32} placeholder={t('discount.label')} value={code} onChange={(e) => setCode(e.target.value)} />
        <button type="submit" className="m-btn m-btn-secondary" disabled={apply.pending || !code.trim()} aria-busy={apply.pending || undefined}>{t('discount.apply')}</button>
      </form>
      {apply.error && <Alert>{text(apply.error)}</Alert>}
    </Card>
  )
}
