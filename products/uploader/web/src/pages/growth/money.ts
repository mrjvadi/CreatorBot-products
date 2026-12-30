// How the shared sales screens write the uploader's four currencies.
import { toMajor, type MoneyConfig } from '@kit/discount'
import type { Currency } from '../../api/payments'
import { amountText, currencyLabel } from '../payments/format'

const PLACES: Record<string, number> = { IRT: 0, TON: 9, TRON: 6, XTR: 0 }

export const saleMoney: MoneyConfig = {
  format: (minor, currency, t) => `${amountText(toMajor(minor, PLACES[currency] ?? 0) || '0')} ${currencyLabel(currency as Currency, t)}`,
  decimals: (currency) => PLACES[currency] ?? 0,
  currencies: Object.keys(PLACES),
  defaultCurrency: 'IRT',
}
