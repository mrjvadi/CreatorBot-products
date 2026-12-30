// Cancelling asks once more, in place.

import { useState } from 'react'
import { useAction } from '@kit/miniapp/resource'
import { Alert, Button } from '@kit/miniapp/ui'
import type { Order } from '../api'
import { useApp } from '../context'
import { useT } from '../i18n'
import { useErrorText } from '../lib/useErrorText'

export function CancelOrder({ order, onChange, onFailed }: { order: Order; onChange: (o: Order) => void; onFailed: () => void }) {
  const { api } = useApp()
  const { t } = useT()
  const text = useErrorText()
  const [sure, setSure] = useState(false)
  const cancel = useAction(async () => {
    try {
      onChange((await api.cancel(order.id)).order)
    } catch (e) {
      onFailed()
      throw e
    }
  })
  return (
    <>
      {sure ? (
        <div className="m-row-buttons">
          <Button variant="danger" busy={cancel.pending} onClick={() => void cancel.run()}>{t('order.cancel_yes')}</Button>
          <Button variant="quiet" onClick={() => setSure(false)}>{t('order.cancel_no')}</Button>
        </div>
      ) : (
        <Button variant="danger" onClick={() => setSure(true)}>{t('order.cancel')}</Button>
      )}
      {cancel.error && <Alert>{text(cancel.error)}</Alert>}
    </>
  )
}
