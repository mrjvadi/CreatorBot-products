import { useState } from 'react'
import { PackageX, SlidersHorizontal } from 'lucide-react'
import { num } from '@kit/miniapp/format'
import { useResource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Message, Row } from '@kit/miniapp/ui'
import type { Catalog, Location, Product } from '../api'
import { Choices } from '../components/Choices'
import { ActionBar, Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { useOrdering } from '../lib/useOrdering'

export function Buy() {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(api.catalog, [])
  return (
    <>
      <Title>{t('buy.title')}</Title>
      <Loaded res={res} skeleton={[44, 220]}>
        {(c) => (c.locations.length === 0 ? <Message icon={PackageX} title={t('buy.none')}><p>{t('buy.none_text')}</p></Message> : <Plans catalog={c} />)}
      </Loaded>
    </>
  )
}

export function useProductText() {
  const { t } = useT()
  return (p: Product) => {
    const volume = p.volume_gb === null ? t('usage.unlimited') : `${num(p.volume_gb)} ${t('unit.gb')}`
    const users = p.user_limit > 0 ? ` · ${t('buy.users', { n: num(p.user_limit) })}` : ''
    return `${volume} · ${num(p.days)} ${t('unit.days')}${users}`
  }
}

function Plans({ catalog }: { catalog: Catalog }) {
  const { t } = useT()
  const { money } = useFormat()
  const { push } = useRouter()
  const describe = useProductText()
  const [first] = catalog.locations
  const [locationId, setLocation] = useState(first!.id)
  const location: Location = catalog.locations.find((l) => l.id === locationId) ?? first!
  const [picked, setPicked] = useState<number | null>(null)
  const product = location.products.find((p) => p.id === picked) ?? location.products[0]
  const start = useOrdering()
  const text = useErrorText()
  return (
    <div className="m-stack">
      {catalog.locations.length > 1 && (
        <div className="chips scroll" role="group" aria-label={t('buy.location')}>
          {catalog.locations.map((l) => (
            <button key={l.id} type="button" className={l.id === location.id ? 'on' : ''} aria-pressed={l.id === location.id} onClick={() => { haptic('select'); setLocation(l.id); setPicked(null) }}>
              {l.label}
            </button>
          ))}
        </div>
      )}
      <Choices
        name="product"
        value={String(product?.id ?? '')}
        onChange={(v) => setPicked(Number(v))}
        items={location.products.map((p) => ({ value: String(p.id), title: p.title, sub: describe(p), side: money(p.price, p.currency) }))}
      />
      {catalog.custom && location.custom && (
        <div className="m-card m-list">
          <Row icon={SlidersHorizontal} title={t('buy.custom')} sub={t('buy.custom_text')} onClick={() => push('custom', { location: String(location.id) })} />
        </div>
      )}
      {start.error && <Alert>{text(start.error)}</Alert>}
      <ActionBar>
        <Button wide disabled={!product} busy={start.pending} onClick={() => product && void start.run({ kind: 'buy', location_id: location.id, product_id: product.id })}>
          {product ? t('continue_price', { price: money(product.price, product.currency) }) : t('buy.pick')}
        </Button>
      </ActionBar>
    </div>
  )
}
