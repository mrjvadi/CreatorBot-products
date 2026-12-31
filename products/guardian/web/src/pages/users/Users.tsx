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
      <div className="card">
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
      </div>
      {page.state === 'loading' && <Skeleton rows={4} />}
      {page.state === 'error' && <Notice kind="error" retry={reload}>{t(page.error)}</Notice>}
      {page.state === 'ok' && page.data.items.length === 0 && <Empty title={t(banned ? 'Nobody is banned' : 'No user found')} />}
      {page.state === 'ok' && page.data.items.length > 0 && (
        <>
          <div className="gd-grid">
            {page.data.items.map((u) => (
              <section key={u.telegram_id} className="card">
                <div className="gd-title"><code>{u.telegram_id}</code></div>
                <dl className="gd-facts">
                  <div><dt>{t('Telegram number')}</dt><dd><code>{u.telegram_id}</code></dd></div>
                  <div><dt>{t('Status')}</dt><dd>{u.banned ? <span className="pill off">{t('Banned')}</span> : u.verified ? <span className="pill ok">{t('Verified')}</span> : <span className="pill">{t('Not verified')}</span>}</dd></div>
                  <div><dt>{t('Last seen')}</dt><dd>{when(u.last_seen)}</dd></div>
                  {u.ban_reason && <div><dt>{t('Note')}</dt><dd>{u.ban_reason}</dd></div>}
                </dl>
                <div className="btn-row gd-push">
                  {u.banned ? (
                    <button type="button" className="secondary" onClick={() => act(() => api.unban(u.telegram_id), 'Unbanned')}>
                      <Undo2 /> {t('Unban')}
                    </button>
                  ) : (
                    <button type="button" className="danger" onClick={() => setBanning(u)}>
                      <Ban /> {t('Ban')}
                    </button>
                  )}
                </div>
              </section>
            ))}
          </div>
          <div className="card g-pager">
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
