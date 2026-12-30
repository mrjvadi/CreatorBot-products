import { ChevronLeft, PackageOpen } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Link } from '@kit/lib'
import type { SettingsSlotContribution } from '../slots'

// Lane B: a pointer from Settings to the Delivery page, so the signature and
// defaults are found where an admin looks for settings.
const c: SettingsSlotContribution = {
  slot: 'cards',
  order: 90,
  render: ({ canEdit }) => <DeliveryLink canEdit={canEdit} />,
}

function DeliveryLink({ canEdit }: { canEdit: boolean }) {
  const { t } = useT()
  if (!canEdit) return null
  return (
    <Link to="/delivery" className="card span-6 st-link">
      <span className="row-ico violet" aria-hidden>
        <PackageOpen />
      </span>
      <div className="grow">
        <h2>{t('Delivery')}</h2>
        <p className="lead">{t('Signature, forward lock and auto-delete defaults, the auto-delete notice and preview chats.')}</p>
      </div>
      <ChevronLeft className="chev flip-ltr" aria-hidden />
    </Link>
  )
}

export default c
