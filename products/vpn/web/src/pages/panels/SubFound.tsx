import { useT } from '@kit/i18n'
import { Notice } from '@kit/ui'
import type { ConnectResult } from '../../api'

/** What «Test connection» learned about what customers of a 3x-ui will get. */
export function SubFound({ probe, typed, onUse }: { probe: ConnectResult; typed: string; onUse: (v: string) => void }) {
  const { t } = useT()
  if (probe.code !== 'ok' || !probe.sub_state) return null
  const url = probe.sub_state === 'ok' ? probe.sub_url : undefined
  if (!url) {
    return probe.configs
      ? <Notice kind="info">{t('No subscription address: customers receive the configs themselves. With a domain here they receive a subscription link.')}</Notice>
      : <Notice kind="warn">{t('No subscription address, and this panel gives no configs (an old version, or the token is not an admin’s). Switch Subscription on there, or type the address here.')}</Notice>
  }
  return (
    <Notice kind="info">
      {t(probe.sub_domain ? 'Customers get a subscription link on the panel’s address:' : 'The panel’s subscription address has no domain, so customers receive the configs. Its address:')} <bdi className="wrap" dir="ltr">{url}</bdi>
      {typed !== url && <button type="button" className="secondary sm sub-use" onClick={() => onUse(url)}>{t('Use this address')}</button>}
    </Notice>
  )
}
