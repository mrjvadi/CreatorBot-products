import { useState } from 'react'
import { Activity, CheckCircle2, ChevronLeft, Database, Download, FileUp, KeyRound, Megaphone, Plus, UserX, Users, X } from 'lucide-react'
import { useMe } from '../../App'
import { insights, type Stats } from '../../api'
import { backupApi } from '../../api/backup'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Progress } from '@kit/chart'
import { DayChart } from '@kit/dayChart'
import { Empty, Notice, PageHead, Skeleton, StatTile } from '@kit/ui'

export function DashboardPage() {
  const { t } = useT()
  const [s, reload] = useLoad(() => insights.stats(), [])
  if (s.state === 'loading') return <Skeleton rows={8} />
  if (s.state === 'error') return <Notice kind="error" retry={reload}>{t(s.error)}</Notice>
  return <View s={s.data} />
}

function View({ s }: { s: Stats }) {
  const { t } = useT()
  const { perms } = useMe()
  const [range, setRange] = useState<7 | 14>(14)
  const days = s.daily.slice(-range)
  const total = days.reduce((sum, day) => sum + day.count, 0)
  const attention: { id: string; tone: 'warn' | 'info'; icon: typeof FileUp; text: string; to: string }[] = []
  if (perms.codes && s.pending_uploads > 0) attention.push({ id: 'up', tone: 'warn', icon: FileUp, text: t('{n} user uploads wait for your approval', { n: n(s.pending_uploads) }), to: '/uploads' })
  if (perms.broadcast && s.open_broadcasts > 0) attention.push({ id: 'bc', tone: 'info', icon: Megaphone, text: t('{n} broadcasts are being sent', { n: n(s.open_broadcasts) }), to: '/broadcast' })
  if (s.users.blocked > 0) attention.push({ id: 'bl', tone: 'info', icon: UserX, text: t('{n} have blocked the bot', { n: n(s.users.blocked) }), to: '/members' })
  return (
    <div className="page-stack">
      <PageHead title={t('Dashboard')} sub={t('A look at users, deliveries and codes.')}>
        {perms.codes && (
          <Link to="/codes/new" className="btn">
            <Plus aria-hidden /> {t('New code')}
          </Link>
        )}
      </PageHead>

      <StorageOffWarning />

      <div className="tiles">
        <StatTile icon={Users} tone="blue" to="/members" label={t('Users')} value={n(s.users.total)} note={t('{n} new today', { n: n(s.users.new_today) })} />
        <StatTile icon={Activity} tone="violet" label={t('Active in 7 days')} value={n(s.users.active_7d)} note={t('{n} in 30 days', { n: n(s.users.active_30d) })} />
        <StatTile icon={Download} tone="teal" label={t('Deliveries today')} value={n(s.deliveries.today)} note={t('{a} in 7 days · {b} in 30 days', { a: n(s.deliveries.d7), b: n(s.deliveries.d30) })} />
        <StatTile icon={KeyRound} tone="amber" to="/codes" label={t('Active codes')} value={n(s.codes.enabled)} note={t('of {total} codes · {files} files', { total: n(s.codes.total), files: n(s.codes.files) })} />
      </div>

      <div className="cols two-one">
        <section className="card">
          <div className="card-head">
            <div>
              <h2>{t('Deliveries per day')}</h2>
              <p className="lead">{total ? t('{n} deliveries', { n: n(total) }) : t('No deliveries yet')}</p>
            </div>
            <div className="seg" role="group" aria-label={t('Deliveries per day')}>
              {([7, 14] as const).map((count) => (
                <button key={count} type="button" aria-pressed={range === count} onClick={() => setRange(count)}>
                  {t(count === 7 ? 'Last 7 days' : 'Last 14 days')}
                </button>
              ))}
            </div>
          </div>
          <DayChart days={days} unitKey="{n} deliveries" label={t('Deliveries per day')} />
        </section>

        <section className="card">
          <div className="card-head">
            <h2>{t('Needs attention')}</h2>
          </div>
          {attention.length === 0 ? (
            <div className="alert-row">
              <span className="alert-ico ok">
                <CheckCircle2 />
              </span>
              <span className="alert-text">{t('Nothing needs your attention')}</span>
            </div>
          ) : (
            <div className="attn">
              {attention.map((a) => (
                <Link key={a.id} to={a.to} className="alert-row">
                  <span className={'alert-ico ' + a.tone}>
                    <a.icon />
                  </span>
                  <span className="alert-text">{a.text}</span>
                  <ChevronLeft className="chev flip-ltr muted" size={16} aria-hidden />
                </Link>
              ))}
            </div>
          )}
        </section>
      </div>

      <div className="cols two-one">
        <section className="card">
          <div className="card-head">
            <div>
              <h2>{t('Most delivered codes (30 days)')}</h2>
            </div>
            <Link to="/codes" className="small">{t('All codes')}</Link>
          </div>
          {s.top_codes.length === 0 ? <p className="muted small">{t('Nothing delivered yet.')}</p> : <TopCodes rows={s.top_codes} />}
        </section>

        <section className="card">
          <div className="card-head">
            <h2>{t('Quick actions')}</h2>
          </div>
          <div className="quick-grid">
            {perms.codes && (
              <Link to="/codes/new" className="quick">
                <Plus aria-hidden /> {t('New code')}
              </Link>
            )}
            {perms.broadcast && (
              <Link to="/broadcast" className="quick violet">
                <Megaphone aria-hidden /> {t('Broadcast')}
              </Link>
            )}
            {perms.codes && (
              <Link to="/uploads" className="quick teal">
                <FileUp aria-hidden /> {t('User uploads')}
              </Link>
            )}
            <Link to="/codes" className="quick amber">
              <KeyRound aria-hidden /> {t('Codes')}
            </Link>
          </div>
        </section>
      </div>

      {s.users.total === 0 && <Empty title={t('Nobody has used the bot yet')}>{t('Put the bot link in your channel; everyone who messages it is counted here.')}</Empty>}
    </div>
  )
}

// Owner-only nudge while the storage channel is off. Silent while loading, on
// error, for non-owners and once dismissed (per browser, per instance).
function StorageOffWarning() {
  const { t } = useT()
  const me = useMe()
  const key = 'uploader.storageWarn.' + (me.instance || '')
  const [hidden, setHidden] = useState(() => {
    try { return localStorage.getItem(key) === '1' } catch { return false }
  })
  const [v] = useLoad(() => (me.owner ? backupApi.storage() : Promise.reject(new Error('skip'))), [me.owner])
  if (!me.owner || hidden || v.state !== 'ok' || v.data.chat !== 0) return null
  function dismiss() {
    setHidden(true)
    try { localStorage.setItem(key, '1') } catch { /* ignore */ }
  }
  return (
    <section className="notice notice-warn" role="note">
      <Database aria-hidden />
      <div>
        <strong>{t('If your bot is banned, the files are lost')}</strong>
        <div>{t('The storage channel is off, so files exist only under this bot token. Turn it on to keep a copy you can use with another bot.')}</div>
        <div style={{ marginTop: 8 }}>
          <Link to="/backup" className="btn sm">{t('Set up the storage channel')}</Link>
        </div>
      </div>
      <button type="button" className="ghost icon" onClick={dismiss} aria-label={t('Hide this warning')} title={t('Hide this warning')}><X aria-hidden /></button>
    </section>
  )
}

function TopCodes({ rows }: { rows: { slug: string; title: string; count: number }[] }) {
  const { t } = useT()
  const sum = Math.max(1, rows.reduce((a, r) => a + r.count, 0))
  const max = Math.max(1, ...rows.map((r) => r.count))
  return (
    <ol className="rank-list">
      {rows.map((r, i) => (
        <li key={r.slug}>
          <Link to={`/codes/${encodeURIComponent(r.slug)}`} className="rankrow">
            <span className="rank">{n(i + 1)}</span>
            <span className="name">
              {r.title} <code>{r.slug}</code>
            </span>
            <span className="val">
              {n(r.count)} <span className="muted small">· {n(Math.round((100 * r.count) / sum))}٪</span>
            </span>
            <Progress value={r.count} max={max} ariaLabel={t('{n} deliveries', { n: n(r.count) })} size="sm" />
          </Link>
        </li>
      ))}
    </ol>
  )
}
