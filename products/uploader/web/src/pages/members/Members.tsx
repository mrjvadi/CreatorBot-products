import { useMemo, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, ArrowUpDown, Ban, Download, MessageSquare, Search, ShieldOff, UserPlus, UserX, Users, Wallet } from 'lucide-react'
import { insights, type Member, type MemberFilter, type MembersPage as Page } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, navigate, useLoad, when } from '@kit/lib'
import { Chip, Empty, Notice, PageHead, Prompt, Skeleton, StatTile, downloadCsv, useToast } from '@kit/ui'
import { MembersSlot } from './slots'
import './members.css'

type SortKey = 'telegram_id' | 'first_seen_at' | 'last_seen_at' | 'downloads'

// The chip labels are dictionary keys; they go through t() where rendered.
const FILTERS: { value: MemberFilter; label: string }[] = [
  { value: '', label: 'All' },
  { value: 'banned', label: 'Banned' },
  { value: 'blocked', label: 'Blocked the bot' },
]

export function MembersPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState<MemberFilter>('')
  const [page, setPage] = useState(1)
  const [data, reload, setData] = useLoad(() => insights.members(q.trim(), filter, page), [q.trim(), filter, page])
  const [banning, setBanning] = useState<Member | null>(null)
  const [messaging, setMessaging] = useState<Member | null>(null)
  const [busy, setBusy] = useState(false)
  const canModerate = me.perms.users

  // replace swaps one member in the loaded page and keeps the banned count
  // honest without a reload (which would flash the skeleton). It reads the
  // page through a ref: the request may outlive the render that started it.
  const latest = useRef(data)
  latest.current = data
  function replace(u: Member) {
    const cur = latest.current
    if (cur.state !== 'ok') return
    const before = cur.data.items.find((x) => x.telegram_id === u.telegram_id)
    if (!before) return
    const delta = (u.banned ? 1 : 0) - (before.banned ? 1 : 0)
    const next: Page = {
      ...cur.data,
      items: cur.data.items.map((x) => (x.telegram_id === u.telegram_id ? u : x)),
      stats: { ...cur.data.stats, banned: Math.max(0, cur.data.stats.banned + delta) },
    }
    setData(next)
  }

  async function ban(u: Member, reason: string) {
    setBanning(null)
    setBusy(true)
    try {
      replace(await insights.ban(u.telegram_id, reason.trim()))
      toast('ok', t('Banned.'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function unban(u: Member) {
    setBusy(true)
    try {
      replace(await insights.unban(u.telegram_id))
      toast('ok', t('Unbanned.'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function message(u: Member, text: string) {
    setMessaging(null)
    setBusy(true)
    try {
      await insights.message(u.telegram_id, text.trim())
      toast('ok', t('Sent'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  const [sort, setSort] = useState<{ key: SortKey; dir: 'asc' | 'desc' }>({ key: 'last_seen_at', dir: 'desc' })
  const items = data.state === 'ok' ? data.data.items : []
  const sorted = useMemo(() => {
    const list = [...items]
    const k = sort.key
    list.sort((x, y) => {
      const a = x[k]
      const b = y[k]
      const c = typeof a === 'number' && typeof b === 'number' ? a - b : String(a ?? '').localeCompare(String(b ?? ''))
      return sort.dir === 'asc' ? c : -c
    })
    return list
  }, [items, sort])
  const flip = (key: SortKey) => setSort((s) => (s.key === key ? { key, dir: s.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: key === 'telegram_id' ? 'asc' : 'desc' }))

  function exportCsv() {
    downloadCsv(
      'members-page-' + (data.state === 'ok' ? data.data.page : 1) + '.csv',
      ['telegram_id', 'first_seen_at', 'last_seen_at', 'downloads', 'banned', 'blocked'],
      sorted.map((u) => [u.telegram_id, u.first_seen_at ?? '', u.last_seen_at ?? '', u.downloads, u.banned ? 1 : 0, u.blocked ? 1 : 0]),
    )
  }

  const actions = (u: Member) =>
    canModerate && (
      <span className="row mb-actions">
        {u.banned ? (
          <button type="button" className="ghost icon" disabled={busy} onClick={() => unban(u)} aria-label={t('Unban') + ' ' + u.telegram_id} title={t('Unban')}>
            <ShieldOff />
          </button>
        ) : (
          <button type="button" className="ghost icon" disabled={busy} onClick={() => setBanning(u)} aria-label={t('Ban') + ' ' + u.telegram_id} title={t('Ban')}>
            <UserX />
          </button>
        )}
        <button type="button" className="ghost icon" disabled={busy || u.blocked} onClick={() => setMessaging(u)} aria-label={t('Message') + ' ' + u.telegram_id} title={t('Message')}>
          <MessageSquare />
        </button>
        <button type="button" className="ghost icon" onClick={() => navigate(`/wallet/${u.telegram_id}`)} aria-label={t('Account') + ' ' + u.telegram_id} title={t('Account')}>
          <Wallet />
        </button>
        <MembersSlot name="actions" ctx={{ member: u, canModerate }} />
      </span>
    )

  const st = data.state === 'ok' ? data.data.stats : null
  const th = (key: SortKey, label: string, cls?: string) => (
    <th className={cls} aria-sort={sort.key === key ? (sort.dir === 'asc' ? 'ascending' : 'descending') : 'none'}>
      <button type="button" onClick={() => flip(key)}>
        {label}
        {sort.key === key ? sort.dir === 'asc' ? <ArrowUp /> : <ArrowDown /> : <ArrowUpDown style={{ opacity: 0.4 }} />}
      </button>
    </th>
  )

  return (
    <div className="page-stack">
      <PageHead title={t('Members')} sub={t('Everyone who has talked to the bot. Only the id is kept; no name, no phone.')} />

      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {st && (
        <div className="tiles">
          <StatTile icon={Users} label={t('All members')} value={n(st.total)} />
          <StatTile icon={UserPlus} tone="teal" label={t('Active 7 days')} value={n(st.active_7d)} note={t('{n} in 30 days', { n: n(st.active_30d) })} />
          <StatTile icon={UserPlus} tone="violet" label={t('New today')} value={n(st.new_today)} />
          <StatTile icon={UserX} tone="danger" label={t('Banned by you')} value={n(st.banned)} note={t('not served, not broadcast to')} />
          <StatTile icon={Ban} tone="amber" label={t('Blocked the bot')} value={n(st.blocked)} note={t('Broadcasts do not reach them')} />
        </div>
      )}

      <div className="toolbar">
        <label className="search">
          <Search />
          <input
            className="ltr"
            aria-label={t('Search id…')}
            placeholder={t('Search id…')}
            inputMode="numeric"
            value={q}
            onChange={(e) => {
              setQ(e.target.value.replace(/\D/g, ''))
              setPage(1)
            }}
          />
        </label>
        <div className="chips" role="group" aria-label={t('Filter')}>
          {FILTERS.map((f) => (
            <Chip
              key={f.value}
              pressed={filter === f.value}
              count={st ? n(f.value === '' ? st.total : f.value === 'banned' ? st.banned : st.blocked) : undefined}
              onClick={() => {
                setFilter(f.value)
                setPage(1)
              }}
            >
              {t(f.label)}
            </Chip>
          ))}
        </div>
        {data.state === 'ok' && (
          <>
            <span className="total">{t('{n} people', { n: n(data.data.total) })}</span>
            <button type="button" className="secondary sm" disabled={sorted.length === 0} onClick={exportCsv}>
              <Download /> {t('Export this page (CSV)')}
            </button>
          </>
        )}
      </div>

      {data.state === 'loading' && <Skeleton rows={6} />}
      {data.state === 'ok' && (
        <>
          {sorted.length === 0 ? (
            <Empty title={q ? t('No member with this id') : t('No members yet')} icon={Users} />
          ) : (
            <>
              <div className="card pad-0 desktop-only">
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        {th('telegram_id', t('Id'))}
                        {th('first_seen_at', t('First seen'))}
                        {th('last_seen_at', t('Last seen'))}
                        {th('downloads', t('Downloads'), 'num')}
                        <th>{t('Status')}</th>
                        {canModerate && (
                          <th>
                            <span className="sr-only">{t('Actions')}</span>
                          </th>
                        )}
                      </tr>
                    </thead>
                    <tbody>
                      {sorted.map((u) => (
                        <tr key={u.telegram_id}>
                          <td data-l={t('Id')}>
                            <code>{u.telegram_id}</code>
                          </td>
                          <td className="muted small" data-l={t('First seen')}>{when(u.first_seen_at)}</td>
                          <td className="small" data-l={t('Last seen')}>{when(u.last_seen_at)}</td>
                          <td className="num" data-l={t('Downloads')}>{n(u.downloads)}</td>
                          <td data-l={t('Status')}>
                            <State u={u} />
                          </td>
                          {canModerate && <td data-l={t('Actions')}>{actions(u)}</td>}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
              <div className="card pad-0 mobile-only">
                <div className="list">
                  {sorted.map((u) => (
                    <div key={u.telegram_id} className="list-item mb-row">
                      <span className={'row-ico ' + (u.banned ? 'danger' : u.blocked ? 'warn' : 'teal')} aria-hidden>
                        <Users />
                      </span>
                      <div className="grow">
                        <div className="title">
                          <code>{u.telegram_id}</code>
                        </div>
                        <div className="meta">
                          <span>{t('last seen {when}', { when: when(u.last_seen_at) })}</span>
                          <span>
                            <Download size={12} /> {n(u.downloads)}
                          </span>
                        </div>
                        {(u.banned || u.blocked) && (
                          <div className="meta" style={{ marginTop: 6 }}>
                            <State u={u} />
                          </div>
                        )}
                      </div>
                      {actions(u)}
                    </div>
                  ))}
                </div>
              </div>

              {data.data.pages > 1 && (
                <div className="row between">
                  <button type="button" className="secondary" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                    {t('Previous')}
                  </button>
                  <span className="muted small">{t('Page {page} of {pages} · {total} people', { page: n(data.data.page), pages: n(data.data.pages), total: n(data.data.total) })}</span>
                  <button type="button" className="secondary" disabled={page >= data.data.pages} onClick={() => setPage(page + 1)}>
                    {t('Next')}
                  </button>
                </div>
              )}
            </>
          )}
        </>
      )}

      <Prompt
        open={banning !== null}
        title={t('Ban {id}', { id: banning?.telegram_id ?? '' })}
        body={t('They are told once and then ignored. Broadcasts skip them. You can lift it any time.')}
        label={t('Reason (optional)')}
        confirmLabel={t('Ban')}
        danger
        onConfirm={(reason) => banning && ban(banning, reason)}
        onClose={() => setBanning(null)}
      />
      <Prompt
        open={messaging !== null}
        title={t('Message {id}', { id: messaging?.telegram_id ?? '' })}
        body={t('Sent as the bot, right now.')}
        label={t('Text')}
        multiline
        confirmLabel={t('Send')}
        onConfirm={(text) => messaging && message(messaging, text)}
        onClose={() => setMessaging(null)}
      />
    </div>
  )
}

// State is the member's pills: banned (with the reason), blocked the bot, or
// reachable. A banned member who also blocked the bot shows both.
function State({ u }: { u: Member }) {
  const { t } = useT()
  if (!u.banned && !u.blocked)
    return (
      <span className="pill ok">
        {t('Reachable')}
      </span>
    )
  return (
    <span className="row" style={{ gap: 4 }}>
      {u.banned && (
        <span className="pill off" title={u.banned_at ? when(u.banned_at) : undefined}>
          <UserX /> {t('banned')}
          {u.ban_reason && <span>· {t('reason: {r}', { r: u.ban_reason })}</span>}
        </span>
      )}
      {u.blocked && (
        <span className="pill off">
          <Ban /> {t('blocked the bot')}
        </span>
      )}
    </span>
  )
}
