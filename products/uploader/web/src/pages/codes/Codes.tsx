import { useCallback, useEffect, useRef, useState } from 'react'
import { ChevronLeft, Clock, FolderPlus, KeyRound, Lock, Plus, Search, SearchX, ShieldCheck, Trash2 } from 'lucide-react'
import type { Code } from '../../api'
import { useMe } from '../../App'
import { codesApi } from '../../api/codes'
import { useT } from '@kit/i18n'
import { Link, describe, n, navigate, when } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import './codes.css'

const PAGE = 30

type Filter = 'all' | 'active' | 'off' | 'expired' | 'password' | 'locked'

const isExpired = (c: Code) => !!c.expires_at && new Date(c.expires_at).getTime() < Date.now()
const matches: Record<Filter, (c: Code) => boolean> = {
  all: () => true,
  active: (c) => c.enabled && !isExpired(c),
  off: (c) => !c.enabled,
  expired: isExpired,
  password: (c) => c.has_password,
  locked: (c) => c.lock_count > 0,
}

// CodesPage lists codes with server-side search and keyset paging, so a bot
// with thousands of codes is as usable as one with ten and the old ones are
// reachable by search.
export function CodesPage() {
  const { t } = useT()
  const me = useMe()
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [items, setItems] = useState<Code[]>([])
  const [next, setNext] = useState('')
  const [total, setTotal] = useState(0)
  const [state, setState] = useState<'loading' | 'ok' | 'error'>('loading')
  const [error, setError] = useState('')
  const [more, setMore] = useState<'idle' | 'loading' | 'error'>('idle')
  const [filter, setFilter] = useState<Filter>('all')
  const seq = useRef(0)

  useEffect(() => {
    const id = window.setTimeout(() => setDebounced(q.trim()), 300)
    return () => window.clearTimeout(id)
  }, [q])

  const load = useCallback((query: string) => {
    const mine = ++seq.current
    setState('loading')
    codesApi.list(query, '', PAGE).then(
      (r) => {
        if (mine !== seq.current) return // a newer search superseded this one
        setItems(r.items)
        setNext(r.next)
        setTotal(r.total)
        setMore('idle')
        setState('ok')
      },
      (e) => {
        if (mine !== seq.current) return
        setError(describe(e))
        setState('error')
      },
    )
  }, [])
  useEffect(() => load(debounced), [debounced, load])

  async function showMore() {
    const mine = seq.current
    setMore('loading')
    try {
      const r = await codesApi.list(debounced, next, PAGE)
      if (mine !== seq.current) return
      setItems((cur) => {
        const seen = new Set(cur.map((c) => c.slug))
        return [...cur, ...r.items.filter((c) => !seen.has(c.slug))]
      })
      setNext(r.next)
      setTotal(r.total)
      setMore('idle')
    } catch {
      if (mine === seq.current) setMore('error')
    }
  }

  const searching = debounced !== ''
  const firstCode = state === 'ok' && !searching && q.trim() === '' && items.length === 0
  const shown = items.filter(matches[filter])
  const count = (f: Filter) => items.filter(matches[f]).length
  const chips: { key: Filter; label: string }[] = [
    { key: 'all', label: t('All') },
    { key: 'active', label: t('Active') },
    { key: 'off', label: t('Disabled') },
    { key: 'expired', label: t('Expired') },
    { key: 'password', label: t('With password') },
    { key: 'locked', label: t('With channel lock') },
  ]
  const open = (slug: string) => navigate(`/codes/${encodeURIComponent(slug)}`)
  return (
    <div className="page-stack">
      <PageHead title={t('Codes')} sub={t('Every code, newest first. Open one to change its settings and files.')}>
        {me.perms.codes && !firstCode && (
          <Link to="/codes/new" className="btn">
            <Plus /> {t('New code')}
          </Link>
        )}
      </PageHead>

      {!firstCode && (
        <div className="toolbar">
          <label className="search">
            <Search aria-hidden="true" />
            <input type="search" placeholder={t('Search code or title…')} aria-label={t('Search codes')} value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
          {state === 'ok' && <span className="total num">{searching ? t('{n} codes match', { n: n(total) }) : t('{n} codes', { n: n(total) })}</span>}
        </div>
      )}
      {state === 'ok' && items.length > 0 && (
        <div className="chips codes-chips" role="group" aria-label={t('Filter codes')}>
          {chips.map((c) => (
            <Chip key={c.key} pressed={filter === c.key} onClick={() => setFilter(c.key)} count={c.key === 'all' ? n(items.length) : n(count(c.key))}>
              {c.label}
            </Chip>
          ))}
        </div>
      )}

      {state === 'error' && (
        <Notice kind="error">
          {t(error)}{' '}
          <button type="button" className="ghost" onClick={() => load(debounced)}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {state === 'loading' && <Skeleton rows={6} />}

      {state === 'ok' &&
        (items.length === 0 ? (
          searching || q.trim() ? (
            <Empty title={t('Nothing found')} icon={SearchX}>
              {t('Try another word.')}
            </Empty>
          ) : (
            <Empty title={t('No codes yet')} icon={FolderPlus}>
              {me.perms.codes ? (
                <>
                  <p>{t('Create your first code, then send its files to the bot.')}</p>
                  <Link to="/codes/new" className="btn">
                    <Plus aria-hidden="true" /> {t('Create a code')}
                  </Link>
                </>
              ) : (
                <p>{t('You may not change codes; view only.')}</p>
              )}
            </Empty>
          )
        ) : shown.length === 0 ? (
          <Empty title={t('No loaded code matches this filter')} icon={SearchX}>
            <button type="button" className="secondary" onClick={() => setFilter('all')}>
              {t('Show all')}
            </button>
          </Empty>
        ) : (
          <>
            <div className="card pad-0 desktop-only">
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>{t('Title')}</th>
                      <th className="num">{t('File')}</th>
                      <th>{t('Conditions')}</th>
                      <th>{t('Status')}</th>
                      <th>{t('Expiry')}</th>
                      <th>{t('Last change')}</th>
                      <th aria-hidden="true" />
                    </tr>
                  </thead>
                  <tbody>
                    {shown.map((c) => (
                      <tr key={c.slug} className="row-link" onClick={() => open(c.slug)}>
                        <td className="codes-title" data-l={t('Title')}>
                          <Link to={`/codes/${encodeURIComponent(c.slug)}`} onClick={(e) => e.stopPropagation()}>
                            {c.title}
                          </Link>
                          {c.title !== c.slug && <code className="slug-chip">{c.slug}</code>}
                        </td>
                        <td className="num" data-l={t('File')}>{n(c.items)}</td>
                        <td data-l={t('Conditions')}>
                          <Gates c={c} />
                        </td>
                        <td data-l={t('Status')}>
                          <Status c={c} />
                        </td>
                        <td className="muted small" data-l={t('Expiry')}>{c.expires_at ? when(c.expires_at) : '—'}</td>
                        <td className="muted small" data-l={t('Last change')}>{when(c.updated_at)}</td>
                        <td className="codes-chev" data-l="">
                          <ChevronLeft size={16} className="flip-ltr" aria-hidden="true" />
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            <div className="card pad-0 mobile-only">
              <div className="list">
                {shown.map((c) => (
                  <Link key={c.slug} to={`/codes/${encodeURIComponent(c.slug)}`} className="list-item codes-card">
                    <div className="grow">
                      <div className="codes-card-top">
                        <span className="title">{c.title}</span>
                        <Status c={c} />
                      </div>
                      <div className="meta">
                        {c.title !== c.slug && <code className="slug-chip">{c.slug}</code>}
                        <span>{t('{n} files', { n: n(c.items) })}</span>
                      </div>
                      <div className="meta">
                        <Gates c={c} />
                      </div>
                    </div>
                    <ChevronLeft className="chev flip-ltr" size={18} aria-hidden="true" />
                  </Link>
                ))}
              </div>
            </div>

            <div className="more-row">
              <span className="muted small num">{t('Showing {shown} of {total}', { shown: n(items.length), total: n(total) })}</span>
              {more === 'error' && <span className="small" style={{ color: 'var(--danger)' }}>{t('Could not load more')}</span>}
              {next && (
                <button type="button" className="secondary" onClick={showMore} disabled={more === 'loading'}>
                  {more === 'loading' ? t('Loading…') : more === 'error' ? t('Try again') : t('Show more')}
                </button>
              )}
            </div>
          </>
        ))}
    </div>
  )
}

function Status({ c }: { c: Code }) {
  const { t } = useT()
  const expired = c.expires_at && new Date(c.expires_at).getTime() < Date.now()
  if (expired)
    return (
      <span className="pill warn">
        <Clock /> {t('Expired')}
      </span>
    )
  return c.enabled ? (
    <span className="pill ok">
      <ShieldCheck /> {t('Enabled')}
    </span>
  ) : (
    <span className="pill off">{t('Disabled')}</span>
  )
}

function Gates({ c }: { c: Code }) {
  const { t } = useT()
  const autoDeleteSeconds = c.auto_delete_seconds ?? (c.auto_delete_minutes ?? 0) * 60
  const parts = [
    c.lock_count > 0 && (
      <span key="l" className="pill">
        <Lock /> {t('{n} channel(s)', { n: n(c.lock_count) })}
      </span>
    ),
    c.has_password && (
      <span key="p" className="pill">
        <KeyRound /> {t('Password')}
      </span>
    ),
    c.limit > 0 && (
      <span key="n" className="pill">
        {t('{n} times', { n: n(c.limit) })}
      </span>
    ),
    autoDeleteSeconds > 0 && (
      <span key="d" className="pill">
        <Trash2 /> {t('delete after {n} seconds', { n: n(autoDeleteSeconds) })}
      </span>
    ),
  ].filter(Boolean)
  return parts.length ? (
    <span className="row" style={{ gap: 4 }}>
      {parts}
    </span>
  ) : (
    <span className="muted">—</span>
  )
}
