import { useState } from 'react'
import { num } from '@kit/miniapp/format'
import { useResource } from '@kit/miniapp/resource'
import { Alert, Button, Card } from '@kit/miniapp/ui'
import type { CustomPlan } from '../api'
import { NumberField } from '../components/NumberField'
import { ActionBar, Loaded, Title } from '../components/Page'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'
import { useFormat } from '../lib/useFormat'
import { useOrdering } from '../lib/useOrdering'

export function Custom({ location }: { location: number }) {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(api.catalog, [])
  return (
    <>
      <Title>{t('buy.custom')}</Title>
      <Loaded res={res}>{(c) => (c.custom ? <Builder plan={c.custom} location={location} label={c.locations.find((l) => l.id === location)?.label ?? ''} /> : <Alert>{t('buy.none')}</Alert>)}</Loaded>
    </>
  )
}

function Slider({ id, label, unit, min, max, value, onChange }: { id: string; label: string; unit: string; min: number; max: number; value: string; onChange: (v: string) => void }) {
  const { t } = useT()
  const n = Number(value)
  const valid = n >= min && n <= max
  return (
    <Card>
      <NumberField id={id} label={label} suffix={unit} value={value} onChange={onChange} />
      <input type="range" className="range" min={min} max={max} value={valid ? n : min} aria-label={label} onChange={(e) => onChange(e.target.value)} />
      <div className="range-ends m-hint"><span>{num(min)}</span><span>{num(max)}</span></div>
      {!valid && <p className="field-error" role="alert">{t('custom.range', { min: num(min), max: num(max) })}</p>}
    </Card>
  )
}

function Builder({ plan, location, label }: { plan: CustomPlan; location: number; label: string }) {
  const { t } = useT()
  const { money } = useFormat()
  const [gb, setGb] = useState(String(plan.gb_min))
  const [days, setDays] = useState(String(plan.days_min))
  const g = Number(gb)
  const d = Number(days)
  const valid = g >= plan.gb_min && g <= plan.gb_max && d >= plan.days_min && d <= plan.days_max
  const price = g * plan.gb_price + d * plan.day_price
  const start = useOrdering()
  const text = useErrorText()
  return (
    <div className="m-stack">
      {label && <p className="m-hint pad">{t('buy.location')}: {label}</p>}
      <Slider id="gb" label={t('custom.volume')} unit={t('unit.gb')} min={plan.gb_min} max={plan.gb_max} value={gb} onChange={setGb} />
      <Slider id="days" label={t('custom.days')} unit={t('unit.days')} min={plan.days_min} max={plan.days_max} value={days} onChange={setDays} />
      <Card className="price-line">
        <span className="m-hint">{t('custom.price')}</span>
        <strong className="amount">{valid ? money(price, plan.currency) : '—'}</strong>
      </Card>
      {start.error && <Alert>{text(start.error)}</Alert>}
      <ActionBar>
        <Button wide disabled={!valid} busy={start.pending} onClick={() => void start.run({ kind: 'custom', location_id: location, gb: g, days: d })}>{t('continue')}</Button>
      </ActionBar>
    </div>
  )
}
