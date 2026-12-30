import { useT } from '@kit/i18n'
import { Link } from '@kit/lib'
import { Notice } from '@kit/ui'

/** Where the numbers would be while the statistics feature is off. */
export function StatsOff() {
  const { t } = useT()
  return (
    <Notice kind="info">
      {t('Statistics are switched off, so no numbers are shown.')} <Link to="/features">{t('Features')}</Link>
    </Notice>
  )
}
