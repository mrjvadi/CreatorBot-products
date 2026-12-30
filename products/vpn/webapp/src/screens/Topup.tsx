import { useState } from 'react'
import { WalletCards } from 'lucide-react'
import { num } from '@kit/miniapp/format'
import { useResource } from '@kit/miniapp/resource'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card, Message } from '@kit/miniapp/ui'
import type { Wallet } from '../api'
import { NumberField } from '../components/NumberField'
import { ActionBar, Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { useOrdering } from '../lib/useOrdering'

export function Topup() {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.wallet(0), [])
  return (
    <>
      <Title>{t('topup.title')}</Title>
      <Loaded res={res}>{(w) => (w.topup ? <Form wallet={w} /> : <Message icon={WalletCards} title={t('topup.off')}><p>{t('topup.off_text')}</p></Message>)}</Loaded>
    </>
  )
}

function Form({ wallet }: { wallet: Wallet }) {
  const { t } = useT()
  const { money } = useFormat()
  const min = wallet.min_topup
  const [value, setValue] = useState(min > 0 ? String(min) : '')
  const amount = Number(value)
  const valid = amount > 0 && amount >= min
  const quick = min > 0 ? [1, 2, 5, 10].map((k) => min * k) : []
  const start = useOrdering()
  const text = useErrorText()
  return (
    <div className="m-stack">
      <Card>
        <NumberField id="topup" label={t('topup.amount')} suffix={money(0, wallet.currency).replace(/^0 /, '')} value={value} onChange={setValue} />
        {quick.length > 0 && (
          <div className="chips">
            {quick.map((q) => (
              <button key={q} type="button" className={amount === q ? 'on' : ''} aria-pressed={amount === q} onClick={() => { haptic('select'); setValue(String(q)) }}>{num(q)}</button>
            ))}
          </div>
        )}
        {value !== '' && <p className={valid ? 'm-hint' : 'field-error'} role={valid ? undefined : 'alert'}>{valid ? money(amount, wallet.currency) : t('topup.min', { min: money(min, wallet.currency) })}</p>}
      </Card>
      {start.error && <Alert>{text(start.error)}</Alert>}
      <ActionBar>
        <Button wide disabled={!valid} busy={start.pending} onClick={() => void start.run({ kind: 'topup', amount })}>{t('continue')}</Button>
      </ActionBar>
    </div>
  )
}
