// How the shared sales screens write this panel's money: whole units, the currency typed.
import type { MoneyConfig } from '@kit/discount'
import { money } from '../../lib/fmt'

export const saleMoney: MoneyConfig = { format: money, decimals: () => 0, defaultCurrency: 'IRT' }
