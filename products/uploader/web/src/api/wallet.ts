// The wallet (account balance). Mirrors internal/web/wallet.go. Amounts are
// decimal strings in the currency's major unit; a ledger delta is signed.

import { call } from './core'
import type { Currency } from './payments'

export type Balance = { currency: Currency; amount: string }
export type LedgerReason = 'topup' | 'purchase' | 'refund' | 'admin_adjust' | 'reversal'
export type LedgerRow = {
  id: number
  currency: Currency
  delta: string
  balance_after: string
  reason: LedgerReason
  payment_id?: number
  ref?: string
  actor?: number
  note?: string
  at: string
}
export type Wallet = { balances: Balance[]; ledger: LedgerRow[]; next: number }
export type Limits = { min: string; max: string; presets: string[] }
export type WalletSettings = { topup_on: boolean; limits: Partial<Record<Currency, Limits>> }

export const walletApi = {
  get: (user: number, before = 0) => call<Wallet>('GET', `api/users/${user}/wallet` + (before ? `?before=${before}` : '')),
  adjust: (user: number, body: { currency: Currency; amount: string; note: string }) => call<Balance>('POST', `api/users/${user}/wallet/adjust`, body),
  settings: () => call<WalletSettings>('GET', 'api/settings/wallet'),
  saveSettings: (s: Partial<WalletSettings>) => call<WalletSettings>('PUT', 'api/settings/wallet', s),
  refundToWallet: (paymentId: number) => call<{ changed: boolean }>('POST', `api/payments/${paymentId}/refund-wallet`),
}
