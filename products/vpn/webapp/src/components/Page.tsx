// A screen's title, its loading states and the bar that holds its one main action.

import type { ReactNode } from 'react'
import { ArrowRight, RefreshCw } from 'lucide-react'
import type { Resource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { canShowBackButton } from '@kit/miniapp/telegram'
import { Alert, Button, Message, Skeleton } from '@kit/miniapp/ui'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'

export function Title({ children, action }: { children: ReactNode; action?: ReactNode }) {
  const { depth, back } = useRouter()
  const { t } = useT()
  return (
    <header className="m-title">
      {depth > 1 && !canShowBackButton() && (
        <button type="button" className="m-icon-btn back-btn" onClick={back} aria-label={t('back')}><ArrowRight /></button>
      )}
      <h1>{children}</h1>
      {action}
    </header>
  )
}

export function Loaded<T>({ res, skeleton, children }: { res: Resource<T>; skeleton?: number[]; children: (data: T) => ReactNode }) {
  const { t } = useT()
  const text = useErrorText()
  if (res.data) {
    return (
      <>
        {res.error && <Alert>{text(res.error)}</Alert>}
        {children(res.data)}
      </>
    )
  }
  if (res.error) {
    return (
      <Message tone="danger" title={t('error.title')}>
        <p>{text(res.error)}</p>
        {res.error.code !== 'not_found' && <Button icon={RefreshCw} onClick={res.reload}>{t('retry')}</Button>}
      </Message>
    )
  }
  return <Skeleton blocks={skeleton} />
}

/** Fixed to the bottom; the spacer keeps the last content clear of it. */
export function ActionBar({ children }: { children: ReactNode }) {
  return (
    <>
      <div className="actionbar-space" />
      <div className="actionbar"><div>{children}</div></div>
    </>
  )
}
