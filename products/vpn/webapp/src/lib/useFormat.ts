// Sentences about amounts, sizes and time, in the person's language.

import { num, sizeParts } from '@kit/miniapp/format'
import type { Money, ServiceStatus } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'

export function useFormat() {
  const { t } = useT()
  const { me } = useApp()
  const money = (amount: number, currency: string) => `${num(amount)} ${me.currency_labels[currency] ?? me.currency_label}`
  return {
    money,
    total: (m: Money) => money(m.amount, m.currency),
    size: (bytes: number) => {
      const p = sizeParts(bytes)
      return t(`size.${p.unit}`, { n: p.value })
    },
    daysLeft: (days: number | null, status: ServiceStatus) => (status === 'expired' ? t('days.ended') : days === null ? t('days.forever') : days === 0 ? t('days.today') : t('days.left', { n: num(days) })),
  }
}
