import { useState } from 'react'
import { ArrowDownLeft, ArrowUpRight, Plus, ReceiptText, ScrollText } from 'lucide-react'
import { dateTime, num } from '@kit/miniapp/format'
import { useAction, useResource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { Alert, Button, Card, Message, Row } from '@kit/miniapp/ui'
import type { LedgerRow, Wallet } from '../api'
import { Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'

export function WalletScreen() {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.wallet(0), [])
  return (
    <>
      <Title>{t('wallet.title')}</Title>
      <Loaded res={res} skeleton={[120, 56, 200]}>{(w) => <Content wallet={w} />}</Loaded>
    </>
  )
}

function Content({ wallet }: { wallet: Wallet }) {
  const { t } = useT()
  const { total } = useFormat()
  const { push } = useRouter()
  return (
    <div className="m-stack">
      <Card className="wallet-head">
        <span className="m-hint">{t('wallet.balance')}</span>
        {wallet.balances.map((b) => <strong key={b.currency} className="amount big">{total(b)}</strong>)}
        {wallet.topup && <Button wide icon={Plus} onClick={() => push('topup')}>{t('wallet.topup_long')}</Button>}
      </Card>
      <div className="m-card m-list">
        <Row icon={ReceiptText} title={t('orders.title')} onClick={() => push('orders')} />
      </div>
      <Ledger wallet={wallet} />
    </div>
  )
}

function Ledger({ wallet }: { wallet: Wallet }) {
  const { api } = useApp()
  const { t } = useT()
  const text = useErrorText()
  const [rows, setRows] = useState<LedgerRow[]>(wallet.rows)
  const [next, setNext] = useState(wallet.next_before)
  const more = useAction(async () => {
    const page = await api.wallet(next)
    setRows((r) => [...r, ...page.rows])
    setNext(page.next_before)
  })
  if (rows.length === 0) {
    return <Card><Message icon={ScrollText} title={t('wallet.empty')}><p>{t('wallet.empty_text')}</p></Message></Card>
  }
  return (
    <>
      <h2 className="m-section">{t('wallet.history')}</h2>
      <div className="m-card m-list">
        {rows.map((r) => <Entry key={r.id} row={r} />)}
      </div>
      {more.error && <Alert>{text(more.error)}</Alert>}
      {next > 0 && <Button variant="quiet" wide busy={more.pending} onClick={() => void more.run()}>{t('more')}</Button>}
    </>
  )
}

function Entry({ row }: { row: LedgerRow }) {
  const { lang } = useT()
  const { money } = useFormat()
  const up = row.delta >= 0
  return (
    <Row
      icon={up ? ArrowDownLeft : ArrowUpRight}
      tone={up ? 'ok' : ''}
      title={row.label}
      sub={dateTime(row.at, lang)}
      value={
        <>
          <span className={`delta ${up ? 'up' : ''}`} dir="ltr">{up ? '+' : '−'}{num(Math.abs(row.delta))}</span>
          <span className="m-hint block">{money(row.balance_after, row.currency)}</span>
        </>
      }
    />
  )
}
