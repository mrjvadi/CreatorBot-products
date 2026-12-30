import { api, type Outgoing } from '../../api'
import { useT } from '@kit/i18n'
import { Notice, Switch } from '@kit/ui'
import { useAction } from '../../components/bits'

/** Where panels see requests come from, shown only while they go out through an outgoing server. */
export function OutgoingCard({ exit, onChange }: { exit: Outgoing; onChange: (v: Outgoing) => void }) {
  const { t } = useT()
  const [run, busy, error] = useAction()
  if (!exit.on) return null
  return (
    <section className="card">
      {exit.address ? (
        <p>
          {t('Allow this address in your panel:')} <bdi dir="ltr">{exit.address}</bdi>
        </p>
      ) : null}
      {!exit.up && <Notice kind="error">{t('The outgoing server does not answer')}</Notice>}
      {error && <Notice kind="error">{t(error)}</Notice>}
      <Switch
        label={t('Stay on this address')}
        hint={t('Off: when its server is down for ten minutes, requests move to another address and you are told. On: they wait for this one.')}
        checked={exit.stay}
        disabled={busy}
        onChange={(v) => void run(async () => onChange(await api.setStay(v)))}
      />
      {exit.plain.length > 0 && (
        <p className="warn-text">{t('Not encrypted (http://) between the outgoing server and: {names}', { names: exit.plain.join(', ') })}</p>
      )}
    </section>
  )
}
