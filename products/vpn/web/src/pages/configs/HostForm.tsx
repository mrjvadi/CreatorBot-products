import { useRef, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { configsApi, type Config, type HostOptions, type Hosts, type Inbound, type StoredHost } from './api'
import { toDraft, toHost, type Draft } from './draft'
import { HostAdvanced } from './HostAdvanced'
import { Preview } from './Preview'

/** Add or edit one host: a name and an address are enough. */
export function HostForm({ config, inbound, host, options, onCancel, onSaved }: {
  config: Config
  inbound: Inbound
  host: StoredHost
  options: HostOptions
  onCancel: () => void
  onSaved: (h: Hosts) => void
}) {
  const { t } = useT()
  const [d, setD] = useState<Draft>(() => toDraft(host))
  const f = useSubmit()
  const focus = useRef<'remark' | 'address'>('remark')
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setD((x) => ({ ...x, [k]: v }))
  const save = () => f.run(async () => onSaved(await configsApi.saveHost(config.id, inbound.key, toHost(d))))
  const insert = (v: string) => set(focus.current, d[focus.current] + `{${v}}`)
  const same = (v: string | number) => (v ? String(v) : t('as the inbound'))
  const text = (key: 'port' | 'sni' | 'host_header' | 'path', label: string, now: string | number, field: string) => (
    <Field label={label}>
      <input className="ltr" autoComplete="off" value={d[key]} inputMode={key === 'port' ? 'numeric' : undefined} placeholder={same(now)} onChange={(e) => set(key, e.target.value)} {...f.bad(field)} />
    </Field>
  )
  return (
    // the dialog is a form: Enter saves the host instead of closing it
    <div className="host-form" onKeyDown={(e) => { if (e.key === 'Enter' && e.target instanceof HTMLInputElement) { e.preventDefault(); void save() } }}>
      <h3>{host.id ? t('Edit host') : t('New host')} · <bdi>{inbound.name || config.title}</bdi></h3>
      <Field label={t('Name shown to the customer')}>
        <input value={d.remark} maxLength={200} onFocus={() => (focus.current = 'remark')} onChange={(e) => set('remark', e.target.value)} placeholder="🇩🇪 {USERNAME}" {...f.bad('remark')} />
      </Field>
      {d.display && <Notice kind="info">{t('Display only: it stands in the customer’s configs and subscription at 127.0.0.1:1 and connects nowhere. Anyone with the subscription link can read the values in its name.')}</Notice>}
      {!d.display && <Field label={t('Address')} hint={t('Domain or IP. Several: separate with a comma, one is picked each time. * becomes a random name.')}>
        <input className="ltr" autoComplete="off" value={d.address} onFocus={() => (focus.current = 'address')} onChange={(e) => set('address', e.target.value)} placeholder="cdn.example.com" {...f.bad('address')} />
      </Field>}
      <details className="var-box">
        <summary>{t('Insert a variable')}</summary>
        <div className="vars">
          {(d.display ? options.info_variables : options.variables).map((v) => (
            <button key={v} type="button" className="chip" dir="ltr" onClick={() => insert(v)}>{`{${v}}`}</button>
          ))}
        </div>
      </details>
      {!d.display && <div className="two-fields">
        {text('port', t('Port'), inbound.port, 'port')}
        {text('sni', 'SNI', inbound.sni, 'sni')}
        {text('host_header', 'Host', inbound.host, 'host_header')}
        {text('path', t('Path'), inbound.path, 'path')}
        <Field label={t('Security')}>
          <select value={d.security} onChange={(e) => set('security', e.target.value)}>
            {options.securities.map((s) => <option key={s} value={s}>{s || t('as the inbound') + (inbound.security ? ` (${inbound.security})` : '')}</option>)}
          </select>
        </Field>
        <Field label={t('Fingerprint')}>
          <select value={d.fingerprint} onChange={(e) => set('fingerprint', e.target.value)}>
            {options.fingerprints.map((s) => <option key={s} value={s}>{s || t('as the inbound') + (inbound.fingerprint ? ` (${inbound.fingerprint})` : '')}</option>)}
          </select>
        </Field>
      </div>}
      <Switch label={t('Use this host')} checked={d.enabled} onChange={(v) => set('enabled', v)} />
      {!d.display && <HostAdvanced d={d} set={set} options={options} alpn={inbound.alpn} />}
      <Preview config={config.id} inbound={inbound.key} draft={d} />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
      <div className="host-actions">
        <button type="button" className="secondary" onClick={onCancel}>{t('Back to hosts')}</button>
        <button type="button" disabled={f.busy || !d.remark.trim()} onClick={() => void save()}>{f.busy && <Loader2 className="spin" />} {t('Save host')}</button>
      </div>
    </div>
  )
}
