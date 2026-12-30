import { useState, type FormEvent } from 'react'
import { Search, User as UserIcon, Users as UsersIcon } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton, Tabs } from '@kit/ui'
import { api, PAGE } from '../../api'

type Group = 'live' | 'history'

export function UsersPage() {
  const { t } = useT()
  const [group, setGroup] = useState<Group>('live')
  const [typed, setTyped] = useState('')
  const [q, setQ] = useState('')
  const [offset, setOffset] = useState(0)
  const [bad, setBad] = useState(false)
  const [data, reload] = useLoad(() => api.users(group, q, offset), [group, q, offset])

  function search(e: FormEvent) {
    e.preventDefault()
    const id = latin(typed).trim()
    if (id && !/^[1-9][0-9]{0,17}$/.test(id)) return setBad(true)
    setBad(false)
    setOffset(0)
    setQ(id)
  }
  const pick = (g: Group) => {
    setGroup(g)
    setOffset(0)
  }

  return (
    <div className="page-stack">
      <PageHead title={t('Users')} />
      <Tabs<Group> label={t('Users')} value={group} onChange={pick} tabs={[{ key: 'live', label: t('Used the bot') }, { key: 'history', label: t('From history') }]} />
      <form className="search" role="search" onSubmit={search}>
        <Search aria-hidden />
        <input type="search" inputMode="numeric" value={typed} aria-label={t('Search by Telegram number')} aria-invalid={bad} placeholder={t('Search by Telegram number')}
          onChange={(e) => {
            setTyped(e.target.value)
            if (e.target.value === '') {
              setBad(false)
              setQ('')
              setOffset(0)
            }
          }} />
      </form>
      {bad && (
        <p className="field-error" role="alert">
          {t('A Telegram number is digits only')}
        </p>
      )}
      {!q && group === 'history' && <Notice kind="info">{t('Taken from older records. It does not mean the bot can message them.')}</Notice>}
      {data.state === 'loading' && <Skeleton rows={6} />}
      {data.state === 'error' && (
        <Notice kind="error" retry={reload}>
          {t(data.error)}
        </Notice>
      )}
      {data.state === 'ok' &&
        (data.data.items.length === 0 ? (
          <Empty icon={UsersIcon} title={q ? t('Nothing found') : group === 'history' ? t('No one is known only from history') : t('No one has used the bot since it started reporting')} />
        ) : (
          <>
            <ul className="card pad-0 list pb-users">
              {data.data.items.map((u) => (
                <li key={u.id} className="list-item">
                  <span className={u.from_history ? 'row-ico warn' : 'row-ico'} aria-hidden>
                    <UserIcon />
                  </span>
                  <span className="grow">
                    <span className="title">
                      <bdi dir="ltr">{u.id}</bdi>
                      {u.from_history && <span className="badge pb-badge">{t('From history')}</span>}
                      {u.blocked && <span className="badge pb-badge">{t('Blocked')}</span>}
                    </span>
                    <span className="meta">
                      <span>{t('Last seen: {at}', { at: u.last_seen ? when(u.last_seen) : t('unknown') })}</span>
                      <span>{t('First seen: {at}', { at: u.first_seen ? when(u.first_seen) : t('unknown') })}</span>
                    </span>
                  </span>
                </li>
              ))}
            </ul>
            <nav className="pb-pager" aria-label={t('Pages')}>
              <span>{t('{from} to {to} of {total}', { from: n(offset + 1), to: n(offset + data.data.items.length), total: n(data.data.total) })}</span>
              <button type="button" className="ghost sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE))}>
                {t('Previous')}
              </button>
              <button type="button" className="ghost sm" disabled={offset + PAGE >= data.data.total} onClick={() => setOffset(offset + PAGE)}>
                {t('Next')}
              </button>
            </nav>
          </>
        ))}
    </div>
  )
}

/** Persian and Arabic digits typed into the search become Latin ones. */
function latin(s: string): string {
  return s.replace(/[۰-۹٠-٩]/g, (d) => String(d.charCodeAt(0) & 0xf))
}
