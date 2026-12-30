import { Pencil, Send } from 'lucide-react'
import { bannerApi } from '../../bannerApi'
import { useT } from '@kit/i18n'
import { Link, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton } from '@kit/ui'
import { BannerForm } from './BannerForm'

/** Loads the banner, then hands it to the form (keyed on its version, so a reload starts the form fresh). */
export function BannerEditPage({ id }: { id: number }) {
  const { t } = useT()
  const [b, reload] = useLoad(() => bannerApi.banner(id), [id])
  return (
    <div className="page-stack">
      <PageHead title={b.state === 'ok' ? b.data.name : t('Banner')} back={{ to: '/banners', label: t('Banners') }} sub={t('Here you set how the post is shown.')}>
        <Link to={`/banners/${id}/content`} className="btn secondary"><Pencil aria-hidden /> {t('Change the post')}</Link>
        <Link to={`/banners/${id}/send`} className="btn"><Send aria-hidden /> {t('Send')}</Link>
      </PageHead>
      {b.state === 'loading' && <Skeleton rows={5} />}
      {b.state === 'error' && <Notice kind="error" retry={reload}>{t(b.error)}</Notice>}
      {b.state === 'ok' && <BannerForm key={b.data.version} banner={b.data} reload={reload} />}
    </div>
  )
}
