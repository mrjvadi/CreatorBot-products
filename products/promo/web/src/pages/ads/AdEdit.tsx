import { api, type Ad } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton } from '@kit/ui'
import { AdForm } from './AdForm'

/** The new/edit page: loads the ad when there is one, then hands it to the form (which keys on the version, so a reload starts it fresh). */
export function AdEditPage({ id }: { id: number | null }) {
  const { t } = useT()
  const me = useMe()
  const [ad, reload] = useLoad<Ad | null>(() => (id === null ? Promise.resolve(null) : api.ad(id)), [id])
  return (
    <div className="page-stack">
      <PageHead title={id === null ? t('New button') : t('Edit the button')} back={{ to: '/ads', label: t('Buttons') }} sub={t('Hours are in Tehran time.')} />
      {ad.state === 'loading' && <Skeleton rows={5} />}
      {ad.state === 'error' && <Notice kind="error" retry={reload}>{t(ad.error)}</Notice>}
      {ad.state === 'ok' && <AdForm key={ad.data?.version ?? 'new'} ad={ad.data} canBots={me.perms.bots} reload={reload} />}
    </div>
  )
}
