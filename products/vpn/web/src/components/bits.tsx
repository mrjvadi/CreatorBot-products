// Small pieces every page of this panel shares.
import type { ReactNode } from 'react'
import { Search } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Notice } from '@kit/ui'
import type { Money } from '../api'
import { entries, money } from '../lib/fmt'

export const STATUS_TONE: Record<string, string> = {
  active: 'ok', fulfilled: 'ok', approved: 'ok', healthy: 'ok',
  pending: 'warn', paid: 'info', on_hold: 'info', limited: 'warn', unknown: '',
  expired: 'off', disabled: 'off', failed: 'off', rejected: 'off', cancelled: '', refunded: 'violet', removed: '', unhealthy: 'off',
}

export const STATUS_LABEL: Record<string, string> = {
  active: 'Active', expired: 'Expired', limited: 'Volume used up', disabled: 'Disabled', on_hold: 'On hold', removed: 'Removed',
  pending: 'Waiting', paid: 'Paid', fulfilled: 'Done', failed: 'Failed', refunded: 'Refunded', cancelled: 'Cancelled',
  approved: 'Approved', rejected: 'Rejected', healthy: 'Healthy', unhealthy: 'Not answering', unknown: 'Not checked',
}

export function StatusPill({ status }: { status: string }) {
  const { t } = useT()
  return <span className={'pill ' + (STATUS_TONE[status] ?? '')}>{t(STATUS_LABEL[status] ?? status)}</span>
}

/** Every currency of a Money map on its own line; a dash when empty. */
export function MoneyLines({ m }: { m: Money | undefined }) {
  const { t } = useT()
  const list = entries(m)
  if (list.length === 0) return <>—</>
  return (
    <>
      {list.map(([cur, v]) => (
        <span key={cur} className="money-line">
          {money(v, cur, t)}
        </span>
      ))}
    </>
  )
}

export function SearchBox({ value, onChange, placeholder }: { value: string; onChange: (v: string) => void; placeholder: string }) {
  return (
    <div className="search">
      <Search aria-hidden />
      <input type="search" value={value} placeholder={placeholder} aria-label={placeholder} onChange={(e) => onChange(e.target.value)} />
    </div>
  )
}

export function ErrorLine({ error }: { error: string }) {
  const { t } = useT()
  return error ? <Notice kind="error">{t(error)}</Notice> : null
}

export function LoadMore({ more, loading, onClick }: { more: boolean; loading: boolean; onClick: () => void }) {
  const { t } = useT()
  if (!more) return null
  return (
    <div className="load-more">
      <button type="button" className="secondary" disabled={loading} onClick={onClick}>
        {t('Show more')}
      </button>
    </div>
  )
}

/** A row of a list card: title, meta line, trailing content. */
export function Row({ title, meta, end, onClick, to }: { title: ReactNode; meta?: ReactNode; end?: ReactNode; onClick?: () => void; to?: string }) {
  const body = (
    <>
      <div className="grow">
        <div className="title">{title}</div>
        {meta && <div className="meta">{meta}</div>}
      </div>
      {end && <div className="row-end">{end}</div>}
    </>
  )
  if (to) return <a className="list-item" href={'#' + to}>{body}</a>
  if (onClick) return <button type="button" className="list-item row-btn" onClick={onClick}>{body}</button>
  return <div className="list-item">{body}</div>
}

export { useAction, useSubmit } from '@kit/discount'
