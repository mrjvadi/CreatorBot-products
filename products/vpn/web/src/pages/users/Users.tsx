import { useEffect, useState } from 'react'
import { Ban } from 'lucide-react'
import { api } from '../../api'
import { useT } from '@kit/i18n'
import { n, when } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { LoadMore, Row, SearchBox } from '../../components/bits'
import { handle } from '../../lib/fmt'
import { usePaged } from '../../lib/paged'

export function UsersPage() {
  const { t } = useT()
  const [query, setQuery] = useState('')
  const [debounced, setDebounced] = useState('')
  useEffect(() => {
    const id = setTimeout(() => setDebounced(query.trim()), 300)
    return () => clearTimeout(id)
  }, [query])
  const list = usePaged((cursor) => api.users(debounced, cursor as string | null), [debounced])
  return (
    <div className="page-stack">
      <PageHead title={t('Users')} sub={t('Everyone who started the bot.')} />
      <div className="toolbar">
        <SearchBox value={query} onChange={setQuery} placeholder={t('Search users')} />
      </div>
      {list.error && <Notice kind="error" retry={list.reload}>{t(list.error)}</Notice>}
      {list.loading && list.items.length === 0 && <Skeleton rows={6} />}
      {!list.loading && !list.error && list.items.length === 0 && <Empty title={t('No user found')} />}
      {list.items.length > 0 && (
        <section className="card pad-0">
          <div className="list">
            {list.items.map((u) => (
              <Row
                key={u.telegram_id}
                to={`/users/${u.telegram_id}`}
                title={<>{u.username ? <bdi dir="ltr">@{u.username}</bdi> : <span className="muted">{t('No username')}</span>} {u.blocked && <span className="pill off"><Ban /> {t('Blocked')}</span>}{u.bot_blocked && <span className="pill warn">{t('Blocked the bot')}</span>}</>}
                meta={<>
                  <bdi dir="ltr">{u.telegram_id}</bdi>
                  <span>{t('Joined {when}', { when: when(u.joined_at) })}</span>
                  <span>{u.last_seen_at ? t('Last visit {when}', { when: when(u.last_seen_at) }) : t('Last visit not recorded')}</span>
                  {u.invited_by > 0 && <span>{t('Invited by')} {handle(u.inviter_name || u.invited_by)}</span>}
                </>}
                end={<span className="pill accent">{t('{n} services', { n: n(u.service_count) })}</span>}
              />
            ))}
          </div>
        </section>
      )}
      <LoadMore more={list.more} loading={list.loading} onClick={list.loadMore} />
    </div>
  )
}
