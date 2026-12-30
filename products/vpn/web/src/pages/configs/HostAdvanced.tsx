import { useT } from '@kit/i18n'
import { Chip, Switch } from '@kit/ui'
import { STATUS_LABEL } from '../../components/bits'
import type { HostOptions } from './api'
import type { Draft } from './draft'

const toggled = (list: string[], v: string) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v])

export function HostAdvanced({ d, set, options, alpn }: { d: Draft; set: <K extends keyof Draft>(k: K, v: Draft[K]) => void; options: HostOptions; alpn: string }) {
  const { t } = useT()
  return (
    <details className="advanced">
      <summary>{t('Advanced')}</summary>
      <span className="field-label">ALPN {d.alpn.length === 0 && <span className="muted small">{alpn || t('as the inbound')}</span>}</span>
      <div className="chips" role="group" aria-label="ALPN">
        {options.alpns.map((a) => <Chip key={a} pressed={d.alpn.includes(a)} onClick={() => set('alpn', toggled(d.alpn, a))}>{a}</Chip>)}
      </div>
      <span className="field-label">{t('Show only to accounts that are')}</span>
      <div className="chips" role="group" aria-label={t('Show only to accounts that are')}>
        {options.statuses.map((s) => <Chip key={s} pressed={d.status.includes(s)} onClick={() => set('status', toggled(d.status, s))}>{t(STATUS_LABEL[s] ?? s)}</Chip>)}
      </div>
      <span className="hint">{t('None chosen: every account.')}</span>
      <Switch label={t('Use the SNI as the Host header')} checked={d.sni_as_host} onChange={(v) => set('sni_as_host', v)} />
      <Switch label={t('Allow an invalid certificate')} hint={t('The customer’s app will not check the certificate. Leave off unless you know why.')} checked={d.allow_insecure} onChange={(v) => set('allow_insecure', v)} />
    </details>
  )
}
