import { useState } from 'react'
import { Wallet } from 'lucide-react'
import { walletApi, type Limits, type WalletSettings } from '../../api/wallet'
import type { Currency } from '../../api/payments'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Field, Notice, Skeleton, Switch, useToast } from '@kit/ui'
import { currencyLabel } from './format'

const CURRENCIES: Currency[] = ['IRT', 'TON', 'TRON', 'XTR']

// The account top-up settings: on or off, and per currency the smallest and
// largest amount and the quick amounts the bot shows as buttons.
export function WalletSettingsCard() {
  const { t } = useT()
  const toast = useToast()
  const [data, reload, setData] = useLoad(() => walletApi.settings(), [])
  const [cur, setCur] = useState<Currency>('IRT')
  const [draft, setDraft] = useState<Limits | null>(null)
  const [busy, setBusy] = useState(false)

  if (data.state === 'loading') return <Skeleton rows={3} />
  if (data.state === 'error') return <Notice kind="error" retry={reload}>{t(data.error)}</Notice>
  const s = data.data
  const saved = s.limits[cur] ?? { min: '', max: '', presets: [] }
  const l = draft ?? saved

  async function save(patch: Partial<WalletSettings>) {
    setBusy(true)
    try {
      setData(await walletApi.saveSettings(patch))
      setDraft(null)
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card wallet-settings">
      <div className="sell-method-head">
        <span className={'row-ico ' + (s.topup_on ? 'ok' : 'warn')} aria-hidden>
          <Wallet />
        </span>
        <div className="grow">
          <h2>{t('Account top-up')}</h2>
          <p className="muted small">{t('Users keep a balance in the bot and pay from it. They charge it with the methods above.')}</p>
        </div>
        <Switch compact checked={s.topup_on} disabled={busy} onChange={(v) => save({ topup_on: v })} label={s.topup_on ? t('On') : t('Off')} />
      </div>
      <div className="sell-form">
        <Field label={t('Currency')}>
          <select value={cur} onChange={(e) => { setCur(e.target.value as Currency); setDraft(null) }}>
            {CURRENCIES.map((c) => (
              <option key={c} value={c}>{currencyLabel(c, t)}</option>
            ))}
          </select>
        </Field>
        <Field label={t('Smallest amount')}>
          <input dir="ltr" inputMode="decimal" value={l.min} onChange={(e) => setDraft({ ...l, min: e.target.value })} />
        </Field>
        <Field label={t('Largest amount')}>
          <input dir="ltr" inputMode="decimal" value={l.max} onChange={(e) => setDraft({ ...l, max: e.target.value })} />
        </Field>
        <Field label={t('Quick amounts')} hint={t('Separated by commas, at most six.')}>
          <input dir="ltr" value={l.presets.join(', ')} onChange={(e) => setDraft({ ...l, presets: e.target.value.split(/[,،\s]+/).filter(Boolean) })} />
        </Field>
      </div>
      <div className="btn-row">
        <button type="button" disabled={busy || !draft} onClick={() => save({ limits: { [cur]: l } })}>
          {t('Save')}
        </button>
      </div>
    </section>
  )
}
