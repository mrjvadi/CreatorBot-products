import { useState } from 'react'
import { Pencil, Plus, Tag, Trash2 } from 'lucide-react'
import { paymentsApi, type Currency, type Plan, type PlanIn } from '../../api/payments'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { Confirm, Empty, Field, Notice, Skeleton, Switch, useToast } from '@kit/ui'
import { PayDialog } from './Dialog'
import { amountText, currencyLabel } from './format'

const CURRENCIES: Currency[] = ['IRT', 'TON', 'TRON', 'XTR']
const blank: PlanIn = { title: '', price: '', currency: 'IRT', duration_days: 30, active: true, sort_order: 0 }

// Plans CRUD. A plan has one currency; the methods offered for it are the ones
// in that currency (IRT: Zarinpal, Zibal, card; TON; TRON; XTR: Stars).
export function Plans({ onCount }: { onCount?: (n: number) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [data, reload] = useLoad(async () => {
    const r = await paymentsApi.plans()
    onCount?.(r.plans.length)
    return r
  }, [])
  const [form, setForm] = useState<{ id: number | null; v: PlanIn } | null>(null)
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState<Plan | null>(null)
  const [all, setAll] = useState<string | null>(null)
  const [allPick, setAllPick] = useState('')

  async function save() {
    if (!form) return
    setBusy(true)
    try {
      if (form.id === null) await paymentsApi.createPlan(form.v)
      else await paymentsApi.updatePlan(form.id, form.v)
      toast('ok', t('Saved'))
      setForm(null)
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  async function toggle(p: Plan) {
    try {
      await paymentsApi.updatePlan(p.id, { title: p.title, price: p.price, currency: p.currency, duration_days: p.duration_days, active: !p.active, sort_order: p.sort_order })
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }
  async function remove() {
    const p = removing
    setRemoving(null)
    if (!p) return
    try {
      await paymentsApi.deletePlan(p.id)
      toast('ok', t('Deleted'))
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }

  async function applyAll() {
    const v = allPick
    setAll(null)
    try {
      const r = await paymentsApi.setAllPaywall(v)
      toast('ok', t('Applied to {n} codes', { n: r.changed }))
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }

  const plans = data.state === 'ok' ? data.data.plans : []
  const set = (patch: Partial<PlanIn>) => form && setForm({ ...form, v: { ...form.v, ...patch } })

  return (
    <div className="page-stack">
      <div className="row between">
        <p className="muted small" style={{ margin: 0 }}>{t('What your users can buy. One currency per plan.')}</p>
        <button type="button" onClick={() => setForm({ id: null, v: blank })}>
          <Plus /> {t('New plan')}
        </button>
      </div>
      {data.state === 'loading' && <Skeleton rows={3} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && plans.length === 0 && (
        <Empty title={t('No plans yet')} icon={Tag}>
          <p className="muted small">{t('Create a plan, then switch on a payment method in Settings.')}</p>
        </Empty>
      )}
      {plans.length > 0 && (
        <div className="sell-plans">
          {plans.map((p) => (
            <section key={p.id} className={'card sell-plan' + (p.active ? '' : ' off')}>
              <div className="sell-plan-head">
                <div className="grow">
                  <h2>
                    <bdi>{p.title}</bdi>
                  </h2>
                  <span className={'pill ' + (p.active ? 'ok' : 'off')}>{p.active ? t('On sale') : t('Off')}</span>
                </div>
                <div className="sell-tools">
                  <Switch compact checked={p.active} onChange={() => toggle(p)} label={p.active ? t('On') : t('Off')} />
                  <button type="button" className="ghost icon" onClick={() => setForm({ id: p.id, v: { title: p.title, price: p.price, currency: p.currency, duration_days: p.duration_days, active: p.active, sort_order: p.sort_order } })} aria-label={t('Edit') + ' ' + p.title} title={t('Edit')}>
                    <Pencil />
                  </button>
                  <button type="button" className="ghost icon" onClick={() => setRemoving(p)} aria-label={t('Delete') + ' ' + p.title} title={t('Delete')}>
                    <Trash2 />
                  </button>
                </div>
              </div>
              <div className="sell-plan-price">
                <strong>{amountText(p.price)}</strong> <span className="muted">{currencyLabel(p.currency, t)}</span>
                <span className="muted small"> · {p.duration_days === 0 ? t('Lifetime') : t('{n} days', { n: n(p.duration_days) })} · <code>#{p.id}</code></span>
              </div>
            </section>
          ))}
        </div>
      )}

      {plans.length > 0 && (
        <section className="card sell-paywall">
          <h2>{t('Paid access for all codes')}</h2>
          <p className="lead">{t('Set who can open every code at once. You can still change a single code on its own page. Codes you create later stay free.')}</p>
          <div className="row">
            <select aria-label={t('Access')} value={allPick} onChange={(e) => setAllPick(e.target.value)} style={{ maxWidth: 320 }}>
              <option value="">{t('Free for everyone')}</option>
              <option value="any">{t('Any active subscription')}</option>
              {plans.map((p) => (
                <option key={p.id} value={'plan:' + p.id}>
                  {t('Only plan')}: {p.title}
                </option>
              ))}
            </select>
            <button type="button" className="secondary" onClick={() => setAll('ask')}>
              {t('Apply to all codes')}
            </button>
          </div>
        </section>
      )}
      <Confirm open={all !== null} title={t('Apply to all codes?')} body={t('This replaces the access setting of every code.')} confirmLabel={t('Apply to all codes')} onConfirm={applyAll} onClose={() => setAll(null)} />
      <PayDialog open={!!form} title={form?.id === null ? t('New plan') : t('Edit plan')} submitLabel={t('Save')} busy={busy} canSubmit={!!form && form.v.title.trim() !== '' && form.v.price.trim() !== ''} onSubmit={save} onClose={() => setForm(null)}>
        {form && (
          <>
            <Field label={t('Title')}>
              <input value={form.v.title} maxLength={60} onChange={(e) => set({ title: e.target.value })} autoFocus />
            </Field>
            <div className="field-row">
              <Field label={t('Currency')}>
                <select value={form.v.currency} onChange={(e) => set({ currency: e.target.value as Currency })}>
                  {CURRENCIES.map((c) => (
                    <option key={c} value={c}>
                      {currencyLabel(c, t)}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label={t('Price')} hint={form.v.currency === 'TON' || form.v.currency === 'TRON' ? t('Decimals allowed') : t('Whole number')}>
                <input value={form.v.price} inputMode="decimal" dir="ltr" onChange={(e) => set({ price: e.target.value })} />
              </Field>
            </div>
            <div className="sell-lifetime">
              <Switch compact checked={form.v.duration_days === 0} onChange={() => set({ duration_days: form.v.duration_days === 0 ? 30 : 0 })} label={t('Lifetime')} />
              <span className="muted small">{t('Never expires; the buyer keeps it and only pays once.')}</span>
            </div>
            {form.v.duration_days !== 0 && (
              <Field label={t('Duration in days')}>
                <input type="number" min={1} max={3650} value={form.v.duration_days} onChange={(e) => set({ duration_days: Number(e.target.value) })} />
              </Field>
            )}
          </>
        )}
      </PayDialog>
      <Confirm open={!!removing} title={t('Delete this plan?')} body={t('A plan with payments, subscribers or a code that needs it cannot be deleted; switch it off instead.')} confirmLabel={t('Delete')} onConfirm={remove} onClose={() => setRemoving(null)} />
    </div>
  )
}
