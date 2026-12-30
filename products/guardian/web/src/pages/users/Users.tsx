import { useEffect, useState } from 'react'
import { Ban, Search, Undo2 } from 'lucide-react'
import { api, type GUser } from '../../api'
import { PageHead } from '@kit/ui'
import { useT } from '@kit/i18n'
import { describe, n, useLoad, when } from '@kit/lib'
import { Chip, Empty, Notice, Prompt, Skeleton, useToast } from '@kit/ui'

export function UsersPage() {
  const { t } = useT()
  const toast = useToast()
  const [q, setQ] = useState('')
  const [banned, setBanned] = useState(false)
  const [offset, setOffset] = useState(0)
  const [page, reload] = useLoad(() => api.users({ q: q.replace(/\D/g, ''), banned, offset }), [q, banned, offset])
  const [banning, setBanning] = useState<GUser | null>(null)
  useEffect(() => setOffset(0), [q, banned])

  async function act(op: () => Promise<unknown>, ok: string) {
    try {
      await op()
      toast('ok', t(ok))
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }
  return (
    <>
      <PageHead title={t('Users')} sub={t('Everyone who opened the bot. Search by Telegram number.')} />
      <div className="card pad-0">
        <div className="toolbar g-toolbar">
          <div className="search">
            <Search />
            <input className="ltr" inputMode="numeric" value={q} placeholder={t('Telegram number')} onChange={(e) => setQ(e.target.value)} aria-label={t('Search')} />
          </div>
          <div className="chips" role="group" aria-label={t('Filter')}>
            <Chip pressed={!banned} onClick={() => setBanned(false)}>
              {t('All')}
            </Chip>
            <Chip pressed={banned} onClick={() => setBanned(true)}>
              {t('Banned')}
            </Chip>
          </div>
          {page.state === 'ok' && <span className="total">{t('{n} users', { n: n(page.data.total) })}</span>}
        </div>
        {page.state === 'loading' && <div style={{ padding: 16 }}><Skeleton rows={4} /></div>}
        {page.state === 'error' && <div style={{ padding: 16 }}><Notice kind="error" retry={reload}>{t(page.error)}</Notice></div>}
        {page.state === 'ok' && page.data.items.length === 0 && <Empty title={t(banned ? 'Nobody is banned' : 'No user found')} />}
        {page.state === 'ok' && page.data.items.length > 0 && (
          <>
            <div className="table-wrap">
              <table className="g-table">
                <thead>
                  <tr>
                    <th>{t('Telegram number')}</th>
                    <th>{t('Status')}</th>
                    <th>{t('Last seen')}</th>
                    <th>{t('Note')}</th>
                    <th aria-label={t('Actions')} />
                  </tr>
                </thead>
                <tbody>
                  {page.data.items.map((u) => (
                    <tr key={u.telegram_id}>
                      <td className="c-id"><code>{u.telegram_id}</code></td>
                      <td className="c-state">
                        {u.banned ? <span className="pill off">{t('Banned')}</span> : u.verified ? <span className="pill ok">{t('Verified')}</span> : <span className="pill">{t('Not verified')}</span>}
                      </td>
                      <td className="c-seen">{when(u.last_seen)}</td>
                      <td className="c-note">{u.ban_reason}</td>
                      <td className="c-act">
                        {u.banned ? (
                          <button type="button" className="ghost icon" title={t('Unban')} aria-label={t('Unban')} onClick={() => act(() => api.unban(u.telegram_id), 'Unbanned')}>
                            <Undo2 />
                          </button>
                        ) : (
                          <button type="button" className="danger icon" title={t('Ban')} aria-label={t('Ban')} onClick={() => setBanning(u)}>
                            <Ban />
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="g-pager">
              <span className="muted small">{t('{n} of {total} shown', { n: n(Math.min(offset + 30, page.data.total)), total: n(page.data.total) })}</span>
              <div className="row">
                <button type="button" className="secondary" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 30))}>
                  {t('Previous')}
                </button>
                <button type="button" className="secondary" disabled={offset + 30 >= page.data.total} onClick={() => setOffset(offset + 30)}>
                  {t('Next')}
                </button>
              </div>
            </div>
          </>
        )}
      </div>
      <Prompt
        open={banning !== null}
        title={t('Ban {id}', { id: banning?.telegram_id ?? '' })}
        body={t('They will not get past the guardian any more.')}
        label={t('Reason (optional)')}
        confirmLabel={t('Ban')}
        danger
        onClose={() => setBanning(null)}
        onConfirm={(reason) => {
          const u = banning
          setBanning(null)
          if (u) act(() => api.ban(u.telegram_id, reason), 'Banned')
        }}
      />
    </>
  )
}
