// More volume, more days, or another location.

import { useState } from 'react'
import { num } from '@kit/miniapp/format'
import { useResource } from '@kit/miniapp/resource'
import { haptic } from '@kit/miniapp/telegram'
import { Alert, Button, Card } from '@kit/miniapp/ui'
import type { NewOrder, ServiceDetail } from '../api'
import { Choices } from '../components/Choices'
import { NumberField } from '../components/NumberField'
import { ActionBar, Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { useOrdering } from '../lib/useOrdering'

type Kind = 'volume' | 'days' | 'move'

export function Extend({ id, kind }: { id: string; kind: Kind }) {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.service(id), [id])
  return (
    <>
      <Title>{t(`service.${kind}`)}</Title>
      <Loaded res={res}>{(s) => (kind === 'move' ? <Move s={s} /> : <Amount s={s} kind={kind} />)}</Loaded>
    </>
  )
}

function Amount({ s, kind }: { s: ServiceDetail; kind: 'volume' | 'days' }) {
  const { t } = useT()
  const options = kind === 'volume' ? s.extras.volume_options : s.extras.day_options
  const unit = kind === 'volume' ? t('unit.gb') : t('unit.days')
  const [value, setValue] = useState(String(options[0] ?? ''))
  const n = Number(value)
  const max = kind === 'volume' ? 10000 : 3650
  const valid = n >= 1 && n <= max
  const price = n * (kind === 'volume' ? s.extras.gb_price : s.extras.day_price)
  return (
    <div className="m-stack">
      <Card>
        <div className="chips" role="group" aria-label={unit}>
          {options.map((o) => (
            <button key={o} type="button" className={n === o ? 'on' : ''} aria-pressed={n === o} onClick={() => { haptic('select'); setValue(String(o)) }}>
              {num(o)} {unit}
            </button>
          ))}
        </div>
        <NumberField id="amount" label={t('extend.custom')} suffix={unit} value={value} onChange={setValue} />
        {value !== '' && !valid && <p className="field-error" role="alert">{t('extend.range', { max: num(max) })}</p>}
      </Card>
      <Submit order={kind === 'volume' ? { kind, service_id: s.id, gb: n } : { kind, service_id: s.id, days: n }} price={price} currency={s.extras.currency} disabled={!valid} />
    </div>
  )
}

function Move({ s }: { s: ServiceDetail }) {
  const { t } = useT()
  const { money } = useFormat()
  const [to, setTo] = useState(s.move_locations[0]?.id ?? 0)
  return (
    <div className="m-stack">
      <p className="m-hint pad">{t('extend.move_text', { from: s.location })}</p>
      <Choices name="location" value={String(to)} onChange={(v) => setTo(Number(v))} items={s.move_locations.map((l) => ({ value: String(l.id), title: l.label, side: s.extras.move_fee ? money(s.extras.move_fee, s.extras.currency) : t('free') }))} />
      <Submit order={{ kind: 'move', service_id: s.id, location_id: to }} price={s.extras.move_fee} currency={s.extras.currency} disabled={!to} />
    </div>
  )
}

function Submit({ order, price, currency, disabled }: { order: NewOrder; price: number; currency: string; disabled: boolean }) {
  const { t } = useT()
  const { money } = useFormat()
  const start = useOrdering()
  const text = useErrorText()
  return (
    <>
      {start.error && <Alert>{text(start.error)}</Alert>}
      <ActionBar>
        <Button wide disabled={disabled} busy={start.pending} onClick={() => void start.run(order)}>
          {disabled || price === 0 ? t('continue') : t('continue_price', { price: money(price, currency) })}
        </Button>
      </ActionBar>
    </>
  )
}
