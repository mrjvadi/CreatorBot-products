import { useState } from 'react'
import type { ReactNode } from 'react'
import { Activity, CheckCircle2, Cpu, Gauge, MemoryStick, Radio, Timer, XCircle, type LucideIcon } from 'lucide-react'
import { insights, type BotStatus } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, rich, when } from '@kit/lib'
import { useStatusStream } from './useStatusStream'
import { Confirm, Notice, PageHead, Skeleton, Switch, useToast, type Tone } from '@kit/ui'

export function StatusPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const { data: d, setData, disconnected } = useStatusStream()
  const [confirmPause, setConfirmPause] = useState(false)
  const [busy, setBusy] = useState(false)

  async function setPaused(paused: boolean) {
    setConfirmPause(false)
    setBusy(true)
    try {
      await insights.pause(paused)
      setData((current) => current && { ...current, paused })
      toast('ok', paused ? t('Bot turned off for users') : t('Bot turned on'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  const reconnecting = t('Live status disconnected. Reconnecting…')
  if (!d) return disconnected ? <Notice kind="warn">{reconnecting}</Notice> : <Skeleton rows={8} />
  const b = d.bot
  const live = b.signal
  const dash = <span className="muted">—</span>

  return (
    <div className="page-stack">
      <PageHead title={t('Bot status')} sub={d.paused ? t('Off for users') : live ? t('Running') : t('No signal')}>
        <span className={'pill ' + (live ? 'ok' : 'off')}>{live ? <CheckCircle2 /> : <XCircle />} {live ? t('Live') : t('No signal')}</span>
      </PageHead>

      {disconnected && <Notice kind="warn">{reconnecting}</Notice>}
      {!live && <Notice kind="error">{t('No signal from the bot: no heartbeat in the last 30 seconds. Either it is down or it cannot reach Redis.')}</Notice>}
      {live && b.rate_limited && (
        <Notice kind="warn">
          {t('Telegram is rate-limiting us (429). Waiting until {when}; sends continue afterwards. {n} times in the last hour.', { when: when(b.retry_until), n: n(b.limits_last_hour) })}
        </Notice>
      )}

      {me.perms.settings && (
        <section className="card">
          <div className="rows">
            <Switch
              checked={!d.paused}
              disabled={busy}
              onChange={(v) => (v ? setPaused(false) : setConfirmPause(true))}
              label={t('Bot is on for users')}
              hint={d.paused ? t('The bot is off for users; they get “temporarily off”. Admins keep working.') : t('Turn it off and users get “temporarily off”. Admins keep working.')}
            />
          </div>
        </section>
      )}
      {!me.perms.settings && d.paused && <Notice kind="warn">{t('The bot is off for users; they get “temporarily off”. Admins keep working.')}</Notice>}

      <div className="tiles st-tiles">
        <Kpi icon={Activity} label={t('Processing right now')} value={live ? <bdi>{n(b.in_flight)}</bdi> : dash} note={t('Messages in the bot’s hands this moment')} />
        <Kpi icon={Gauge} tone="violet" label={t('Messages per minute')} value={live ? <bdi>{n(b.updates_last_minute)}</bdi> : dash} note={live ? t('{n} in the last hour', { n: n(b.updates_last_hour) }) : undefined} />
        <Kpi
          icon={Radio}
          tone={live && b.rate_limited ? 'amber' : 'teal'}
          label={t('Telegram limit')}
          value={live ? <bdi>{b.rate_limited ? t('Active') : t('No')}</bdi> : dash}
          note={live ? t('{a} in the last hour · {b} since start', { a: n(b.limits_last_hour), b: n(b.limits_total) }) : undefined}
        />
        <Kpi icon={Cpu} label="CPU" value={live ? <><bdi>{n(b.cpu_percent, { maximumFractionDigits: 1 })}</bdi><span className="unit ltr">%</span></> : dash} note={t('one core = 100%')} />
        <Kpi icon={MemoryStick} tone="violet" label={t('Memory (RSS)')} value={live ? <><bdi>{n(b.rss_bytes / 1048576, { maximumFractionDigits: 0 })}</bdi><span className="unit ltr">MB</span></> : dash} note={live ? t('{n} goroutines', { n: n(b.goroutines) }) : undefined} />
        <Kpi icon={Timer} tone="teal" label={t('Uptime')} value={live ? uptime(t, b.uptime_s) : dash} note={live ? t('{n} messages since start', { n: n(b.handled) }) : undefined} />
      </div>

      <div className="grid">
        <section className="card span-6">
          <div className="card-head">
            <div>
              <h2>{t('Connections')}</h2>
            </div>
          </div>
          <div className="list st-deps">
            {d.deps.map((x) => (
              <div key={x.name} className="list-item">
                <span className={'row-ico ' + (x.ok ? 'ok' : 'danger')}>{x.ok ? <CheckCircle2 /> : <XCircle />}</span>
                <div className="grow">
                  <div className="title">{t(depLabel(x.name))}</div>
                  {x.error && <div className="meta">{t(x.error)}</div>}
                </div>
                <span className={'pill ' + (x.ok ? 'ok' : 'off')}>
                  {x.ok ? <bdi className="num">{n(x.latency_ms)} <span className="ltr">ms</span></bdi> : t('down')}
                </span>
              </div>
            ))}
          </div>
        </section>

        <section className="card span-6">
          <div className="card-head">
            <div>
              <h2>{t('Queued work')}</h2>
            </div>
          </div>
          <div className="st-queues">
            <div className="kv"><span className="muted small">{t('Auto-delete of delivered files')}</span><b className="num">{n(d.queues.auto_deletes)}</b></div>
            <div className="kv"><span className="muted small">{t('Auto-delete of broadcast messages')}</span><b className="num">{n(d.queues.broadcast_deletes)}</b></div>
            <div className="kv"><span className="muted small">{t('Broadcasts sending')}</span><b className="num">{n(d.queues.open_broadcasts)}</b></div>
          </div>
          {live && (
            <p className="muted small" style={{ marginTop: 12 }}>
              {rich(t('Version {v} on {host} (pid {pid}) · {go} · last message {a} · last heartbeat {b}'), {
                v: <code>{b.version}</code>,
                host: <code>{b.host}</code>,
                pid: n(b.pid),
                go: b.go_version,
                a: when(b.last_update),
                b: when(b.seen_at),
              })}
            </p>
          )}
        </section>
      </div>

      {live && b.last_error && (
        <details className="card status-last-error">
          <summary>{t('Last error ({when}):', { when: when(b.last_error_at) })}</summary>
          <code dir="ltr">{b.last_error}</code>
        </details>
      )}

      <Confirm
        open={confirmPause}
        title={t('Turn off for users?')}
        body={t('Users get “the bot is temporarily off” instead of files. Admins and the panel keep working. Turn it back on whenever you like.')}
        confirmLabel={t('Turn off')}
        onConfirm={() => setPaused(true)}
        onClose={() => setConfirmPause(false)}
      />
    </div>
  )
}

// KPI tile that takes a node as its value, so a unit can follow the number
// (number first, unit second, each isolated) in right-to-left text.
function Kpi({ icon: Icon, label, value, note, tone = 'blue' }: { icon: LucideIcon; label: string; value: ReactNode; note?: string; tone?: Tone }) {
  return (
    <div className={'tile tone-' + tone}>
      <div className="tile-top">
        <span className="tile-ico" aria-hidden>
          <Icon />
        </span>
        <span className="tile-label">{label}</span>
      </div>
      <div className="tile-value">{value}</div>
      {note && <div className="tile-note">{note}</div>}
    </div>
  )
}

type T = (key: string, params?: Record<string, string | number>) => string

function uptime(t: T, s: number): string {
  if (s < 3600) return t('{n} minutes', { n: n(Math.floor(s / 60)) })
  if (s < 86400) return t('{n} hours', { n: n(Math.floor(s / 3600)) })
  return t('{n} days', { n: n(Math.floor(s / 86400)) })
}

// The dependency names map to dictionary keys; an unknown name shows as is.
function depLabel(name: string): string {
  const m: Record<string, string> = { postgres: 'Database (Postgres)', redis: 'Redis / Dragonfly', nats: 'NATS', telegram: 'Telegram' }
  return m[name] ?? name
}

export type { BotStatus }
