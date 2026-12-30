import { useState } from 'react'
import { Download } from 'lucide-react'
import { userDeliveriesApi, type UserDelivery } from '../../../api/discovery'
import { useT } from '@kit/i18n'
import { Link, describe, n, useLoad, when } from '@kit/lib'
import { Confirm, Empty, Notice, Skeleton, useToast } from '@kit/ui'
import type { SlotContribution } from '../../../slots'
import type { MembersSlotContext } from '../slots'

// Per member: the codes they received, and giving their download limit back.
function Downloads({ id }: { id: number }) {
  const { t } = useT()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [reset, setReset] = useState<UserDelivery | 'all' | null>(null)
  const [list, reload] = useLoad(() => (open ? userDeliveriesApi.list(id) : Promise.resolve(null)), [open, id])

  async function doReset() {
    const what = reset
    setReset(null)
    try {
      await userDeliveriesApi.reset(id, what && what !== 'all' ? what.slug : undefined)
      toast('ok', t('Downloads reset'))
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }
  return (
    <>
      <button type="button" className="ghost" onClick={() => setOpen(true)}>
        <Download /> {t('Downloads')}
      </button>
      {open && (
        <dialog
          ref={(d) => {
            if (d && !d.open) d.showModal()
          }}
          onClose={() => setOpen(false)}
          style={{ maxWidth: 520, width: '100%' }}
        >
          <h2>{t('What this person received')}</h2>
          <p className="muted small"><code className="ltr">{id}</code></p>
          {list.state === 'loading' && <Skeleton rows={3} />}
          {list.state === 'error' && <Notice kind="error">{t(list.error)}</Notice>}
          {list.state === 'ok' && list.data && list.data.deliveries.length === 0 && <Empty title={t('Nothing received yet')} />}
          {list.state === 'ok' && list.data && list.data.deliveries.length > 0 && (
            <div className="list">
              {list.data.deliveries.map((d) => (
                <div key={d.slug} className="list-item">
                  <div className="grow">
                    <div className="title"><Link to={`/codes/${encodeURIComponent(d.slug)}`}><code className="ltr">{d.slug}</code></Link></div>
                    <div className="meta muted small">{t('{a} counted of {b} received', { a: n(d.counted), b: n(d.total) })} · {when(d.last)}</div>
                  </div>
                  <button type="button" className="ghost" disabled={d.counted === 0} onClick={() => setReset(d)}>{t('Reset')}</button>
                </div>
              ))}
            </div>
          )}
          <div className="actions">
            {list.state === 'ok' && list.data && list.data.deliveries.some((d) => d.counted > 0) && (
              <button type="button" className="secondary" onClick={() => setReset('all')}>{t('Reset all of this person\'s downloads')}</button>
            )}
            <button type="button" onClick={() => setOpen(false)}>{t('Close')}</button>
          </div>
        </dialog>
      )}
      <Confirm open={!!reset} title={t('Reset downloads?')} body={t('Their download limit starts again. The history and the statistics stay.')} confirmLabel={t('Reset')} onConfirm={doReset} onClose={() => setReset(null)} />
    </>
  )
}

const c: SlotContribution<MembersSlotContext> = {
  slot: 'actions',
  order: 50,
  render: ({ member, canModerate }) => (canModerate ? <Downloads id={member.telegram_id} /> : null),
}
export default c
