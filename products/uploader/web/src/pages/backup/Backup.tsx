/* Page spec — «پشتیبان و کانال ذخیره» (/backup, perm: settings)
 * ──────────────────────────────────────────────────────────────────────────
 * Audit of what the bot's /storage, /backup and /restore already do, and
 * where each piece lands here (owner's rule: the panel exposes every bot
 * feature — nothing bot-only survives):
 *
 *   bot feature                                    | panel coverage
 *   ------------------------------------------------|---------------------------------
 *   /storage (state, counts, two warnings)          | Storage card: pill + tiles + Notices
 *   /storage <chat>  (admin-rights-gated turn on)   | chat-id field + "Turn on"; refusal
 *                                                    |   reason -> actionable sentence
 *   /storage off                                    | "Turn off" button
 *   /storage sync                                   | "Sync" button + inline result,
 *                                                    |   re-run while remaining
 *   can_check_rights / can_sync false (host didn't  | Notice replacing the control, not a
 *     wire the rights check / sender)               |   button that silently fails
 *   /backup (file, bot's 20 MB cap -> panel instead) | Download card, always via the panel
 *   /restore [admins] (preview -> confirm -> apply)  | Restore card: pick file -> BOTH
 *                                                    |   policies previewed in parallel (a
 *                                                    |   skip-policy preview says nothing
 *                                                    |   about the items of a code that
 *                                                    |   already exists, which is exactly
 *                                                    |   what "replace" is about to touch)
 *                                                    |   -> each button states its own
 *                                                    |   preview's numbers -> result
 *   restore history, backup history                 | History card, two tables
 *
 * States per section (each loads independently so one slow/failed call does
 * not block the rest of the page):
 *   Storage   loading (Skeleton) / error (Notice+retry) / ok
 *     ok sub-states: off (chat-id form) · on, rights-checked · on, can't verify
 *     sync sub-states: idle / busy / result (copied+failed, remaining or done)
 *   Download   static (no load state — it's a link + explanatory text)
 *   Restore    idle (file picker) / previewing (both policies, parallel) /
 *              preview error (both failed) / preview ready (one or both
 *              succeeded — a failed side says so and disables its own
 *              button, the other stays usable) / applying / apply error
 *              (preview kept) / applied
 *   History    loading / error+retry / empty (per table) / ok
 *
 * Layout:
 *   1440×900 — content column (max-width already set by .content) holds four
 *   stacked cards: Storage, Download, Restore, History. Storage's six counts
 *   sit in the shared .tiles grid (3-4 per row at this width). Restore's
 *   confirm row holds Cancel plus one column per policy; each column carries
 *   its own button directly over its own one-line outcome (the item impact
 *   for "replace", or why that side could not be checked) so the two
 *   policies' numbers are never read as one shared statement. The secondary
 *   counts (folders/locks/plans/settings/file meta) that do not depend on
 *   which policy was dry-run are behind a <details>, so the stale-item
 *   sentence and the two buttons are never pushed down by a wall of numbers
 *   nobody needs to decide.
 *   390×844 — same stacking, .tiles collapses to 2 columns (shared rule), the
 *   chat-id field + "Turn on" button stack, and the confirm row's three
 *   columns stack full-width (.bk-confirm/.bk-confirm-option) so each button
 *   stays a 44px+ tap target with no horizontal scroll anywhere on the page.
 *
 * Components reused as-is: card/h2/lead, .tiles/StatTile, Notice (error/warn/
 * ok), Skeleton, Switch is NOT used for the storage toggle — turning it on
 * needs a chat id first, so it is a field + button, not a one-click switch
 * (Switch stays for truly instant settings elsewhere). Field, table/.table-
 * wrap, Empty. New, scoped: backup.css (.bk-*) for the file picker, the
 * summary layout, and the confirm row.
 */
import { useId, useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  DatabaseBackup,
  Download,
  Power,
  RefreshCw,
  Upload,
} from 'lucide-react'
import { backupApi, type BackupHistory, type RestoreProblem, type RestoreView, type StorageSetResult, type StorageSyncResult, type StorageView } from '../../api/backup'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, type Loaded, n, reasonText, useLoad, when } from '@kit/lib'
import { Progress } from '@kit/chart'
import { Empty, Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import './backup.css'

export function BackupPage() {
  const { t } = useT()
  const [history, reloadHistory] = useLoad(() => backupApi.history(), [])
  const [storage, reloadStorage] = useLoad(() => backupApi.storage(), [])
  return (
    <div className="page-stack">
      <PageHead title={t('Backup and storage channel')} sub={t('The storage channel, a full backup, and restoring one back.')} />
      {storage.state === 'loading' && <Skeleton rows={4} />}
      {storage.state === 'error' && (
        <Notice kind="error">
          {t(storage.error)}{' '}
          <button type="button" className="ghost" onClick={reloadStorage}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {storage.state === 'ok' && (
        <>
          <SummaryCard v={storage.data} history={history} />
          <AttentionList v={storage.data} reload={reloadStorage} />
          <StorageSection v={storage.data} reload={reloadStorage} />
        </>
      )}
      <BackupSection view={history} reload={reloadHistory} />
      <RestoreSection onApplied={reloadHistory} />
    </div>
  )
}

// ── summary + attention ─────────────────────────────────────────────────────

function SummaryCard({ v, history }: { v: StorageView; history: Loaded<BackupHistory> }) {
  const { t } = useT()
  const on = v.chat !== 0
  const s = v.stats
  const last = history.state === 'ok' ? history.data.backups[0] : undefined
  return (
    <section className="card hero bk-hero">
      <div className="bk-hero-top">
        <span className={'pill ' + (on ? 'ok' : 'off')}>
          {on && <CheckCircle2 />} {on ? t('Storage channel on') : t('Storage channel off')}
        </span>
        {on && <code className="ltr">{v.chat}</code>}
      </div>
      <div className="bk-hero-main">
        <div className="bk-hero-num">
          <bdi>{n(s.with_copy)}</bdi>
          <span className="muted"> / <bdi>{n(s.items)}</bdi></span>
        </div>
        <div className="muted small">{t('items have a copy in the storage channel')}</div>
      </div>
      <Progress value={s.with_copy} max={Math.max(1, s.items)} ariaLabel={t('Copy coverage')} tone="accent" />
      <div className="bk-hero-foot muted small">
        {last ? t('Last backup: {when}', { when: when(last.created_at) }) : history.state === 'ok' ? t('No backups yet') : ''}
      </div>
    </section>
  )
}

function AttentionList({ v, reload }: { v: StorageView; reload: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const s = v.stats
  const [ask, setAsk] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function forget() {
    setBusy(true)
    setError('')
    try {
      const r = await backupApi.forgetMissing()
      toast('ok', t('{n} references forgotten', { n: n(r.forgotten) }))
      setAsk(false)
      reload()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  const items: { key: string; text: string; extra?: React.ReactNode }[] = []
  if (s.foreign_without_copy > 0) items.push({ key: 'f', text: t('{n} items were uploaded under another token and have no copy in the storage channel: they can never be delivered.', { n: n(s.foreign_without_copy) }) })
  if (s.other_chat > 0) items.push({ key: 'o', text: t('{n} copies sit in a chat other than the one configured now; the bot only copies from its own storage channel, so they are never used.', { n: n(s.other_chat) }) })
  if (s.missing_copy > 0)
    items.push({
      key: 'm',
      text: t('For {n} files the bot could not read the saved copy (for example it is not yet an admin of the channel). They were not deleted.', { n: n(s.missing_copy) }),
      extra: !ask ? (
        <button type="button" className="secondary sm" onClick={() => setAsk(true)}>
          {t('Forget these copies')}
        </button>
      ) : (
        <div className="bk-ask">
          <span className="small">{t('Delete only these {n} saved references? The files themselves are not touched.', { n: n(s.missing_copy) })}</span>
          <div className="btn-row">
            <button type="button" className="secondary sm" onClick={() => setAsk(false)} disabled={busy}>
              {t('Cancel')}
            </button>
            <button type="button" className="sm" onClick={forget} disabled={busy}>
              {t('Yes, forget them')}
            </button>
          </div>
        </div>
      ),
    })
  if (!v.can_check_rights) items.push({ key: 'r', text: t('This host has not wired up the admin-rights check, so the storage channel cannot be switched on here.') })
  if (items.length === 0 && !error) return null
  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <AlertTriangle /> {t('Needs attention')}
          </h2>
        </div>
        <span className="pill warn">{n(items.length)}</span>
      </div>
      <div className="attn">
        {items.map((i) => (
          <div key={i.key} className="alert-row">
            <span className="alert-ico warn" aria-hidden>
              <AlertTriangle />
            </span>
            <div className="alert-text">
              <div>{i.text}</div>
              {i.extra && <div className="bk-attn-extra">{i.extra}</div>}
            </div>
          </div>
        ))}
      </div>
      {error && <Notice kind="error">{t(error)}</Notice>}
    </section>
  )
}

// ── storage channel ─────────────────────────────────────────────────────────

function StorageSection({ v, reload }: { v: StorageView; reload: () => void }) {
  const { t } = useT()
  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <Database /> {t('Storage channel')}
          </h2>
          <p className="lead">{t('Every file an admin attaches is also copied into this channel, so it survives a token change or moving to another bot.')}</p>
        </div>
      </div>
      <StorageCard v={v} reload={reload} />
    </section>
  )
}

function StorageCard({ v, reload }: { v: StorageView; reload: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const on = v.chat !== 0
  const s = v.stats
  const [chatInput, setChatInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sync, setSync] = useState<StorageSyncResult | null>(null)
  const [syncBusy, setSyncBusy] = useState(false)
  const [after, setAfter] = useState<{ r: StorageSetResult; off: boolean } | null>(null)
  const [syncError, setSyncError] = useState('')
  const chatId = useId()

  const validChat = /^-?\d{1,20}$/.test(chatInput.trim())

  async function turnOn() {
    setBusy(true)
    setError('')
    try {
      const r = await backupApi.setStorage(Number(chatInput.trim()))
      toast('ok', t('Storage channel set to {title}', { title: r.title || String(r.chat) }))
      setChatInput('')
      setAfter({ r, off: false })
      reload()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  async function turnOff() {
    setBusy(true)
    setError('')
    try {
      const r = await backupApi.setStorage(0)
      toast('ok', t('Storage channel turned off'))
      setAfter({ r, off: true })
      reload()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  async function runSync() {
    setSyncBusy(true)
    setSyncError('')
    try {
      const r = await backupApi.sync()
      setSync(r)
      reload()
    } catch (e) {
      setSyncError(describe(e))
    } finally {
      setSyncBusy(false)
    }
  }

  return (
    <>
      {after && (after.r.copies_unused > 0 || after.off) && (
        <Notice kind="warn">
          {after.r.copies_unused > 0 && <p>{t('{n} files have their copy in another channel; they were not deleted, but they are not used until the storage channel is set to that channel again.', { n: n(after.r.copies_unused) })}</p>}
          {after.off && <p>{t('Without the storage channel, a banned or replaced bot cannot send the old files.')}</p>}
        </Notice>
      )}

      {!on && v.can_check_rights && (
        <div className="bk-on-form">
          <Field label={t('Channel chat id')} hint={t('A channel id, usually starting with -100. Add the bot to the channel as an admin first and let it post.')}>
            <input id={chatId} className="ltr" dir="ltr" inputMode="numeric" value={chatInput} onChange={(e) => setChatInput(e.target.value.replace(/[^\d-]/g, ''))} placeholder="-1001234567890" disabled={busy} />
          </Field>
          <button type="button" onClick={turnOn} disabled={busy || !validChat}>
            <Power /> {t('Turn the channel on')}
          </button>
        </div>
      )}
      {on && (
        <div className="row">
          <button type="button" className="secondary" onClick={turnOff} disabled={busy}>
            <Power /> {t('Turn the channel off')}
          </button>
          <span className="muted small">{t('Existing copies stay in place.')}</span>
        </div>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}

      <details className="bk-details">
        <summary>{t('Copy details')}</summary>
        <dl className="bk-summary-grid">
          <div><dt>{t('No copy yet')}</dt><dd>{n(s.without_copy)}</dd></div>
          <div><dt>{t('Cannot be delivered')}</dt><dd>{n(s.foreign_without_copy)}</dd></div>
          <div><dt>{t('Delivered via the copy')}</dt><dd>{n(s.foreign_with_copy)}</dd></div>
          <div><dt>{t('Copy in another chat')}</dt><dd>{n(s.other_chat)}</dd></div>
        </dl>
      </details>

      <div className="bk-sync">
        <h3>
          <RefreshCw /> {t('Sync older files')}
        </h3>
        <p className="lead">{t('Copies files uploaded before the channel was on, a limited batch at a time.')}</p>
        {!v.can_sync ? (
          <Notice kind="warn">{t('This host has not wired up sending into the storage channel, so sync cannot run here.')}</Notice>
        ) : (
          <>
            <button type="button" className="secondary" onClick={runSync} disabled={syncBusy || !on}>
              <RefreshCw /> {sync?.remaining ? t('Run sync again') : t('Sync now')}
            </button>
            {!on && <span className="hint">{t('Turn the channel on first.')}</span>}
            {syncError && <Notice kind="error">{t(syncError)}</Notice>}
            {sync && (
              <p className="bk-sync-result">
                {t('{copied} copied, {failed} failed', { copied: n(sync.copied), failed: n(sync.failed) })}
                {sync.retry_after_seconds ? (
                  <span className="pill warn">
                    <AlertTriangle /> {t('Telegram asked to slow down; try again in about {s}s', { s: sync.retry_after_seconds })}
                  </span>
                ) : sync.remaining ? (
                  <span className="pill warn">{t('More files are waiting')}</span>
                ) : (
                  <span className="pill ok">{t('Nothing left to sync')}</span>
                )}
              </p>
            )}
          </>
        )}
      </div>
    </>
  )
}

// ── backup now + history ─────────────────────────────────────────────────

function fmtBytes(b: number): string {
  if (b < 1024) return `${b} B`
  const kb = b / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  return `${(kb / 1024).toFixed(1)} MB`
}

function BackupSection({ view, reload }: { view: Loaded<BackupHistory>; reload: () => void }) {
  const { t } = useT()
  const [tab, setTab] = useState<'backups' | 'restores'>('backups')
  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <Download /> {t('Download a backup')}
          </h2>
          <p className="lead">{t('Codes, items, folders, locks, plans, settings and admins — everything needed to rebuild the catalogue.')}</p>
        </div>
        <a className="btn" href="api/backup" download>
          <Download /> {t('Download backup')}
        </a>
      </div>
      <p className="muted small">{t('Not in the file: gateway keys, and the files themselves. A Telegram file id only works with the bot token that uploaded it; an item with a storage-channel copy survives a token change, the rest must be sent again.')}</p>

      <div className="bk-history-head">
        <div className="seg" role="group" aria-label={t('History')}>
          <button type="button" aria-pressed={tab === 'backups'} onClick={() => setTab('backups')}>
            {t('Backups taken')}
          </button>
          <button type="button" aria-pressed={tab === 'restores'} onClick={() => setTab('restores')}>
            {t('Restores applied')}
          </button>
        </div>
        <button type="button" className="ghost sm" onClick={reload}>
          <RefreshCw /> {t('Refresh')}
        </button>
      </div>
      {view.state === 'loading' && <Skeleton rows={4} />}
      {view.state === 'error' && <Notice kind="error" retry={reload}>{t(view.error)}</Notice>}
      {view.state === 'ok' && tab === 'backups' &&
        (view.data.backups.length === 0 ? (
          <Empty title={t('No backups yet')} icon={DatabaseBackup} />
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{t('When')}</th>
                  <th>{t('Source')}</th>
                  <th className="num">{t('Codes')}</th>
                  <th className="num">{t('Items')}</th>
                  <th className="num">{t('Size')}</th>
                  <th className="num">{t('By')}</th>
                </tr>
              </thead>
              <tbody>
                {view.data.backups.map((b) => (
                  <tr key={b.id}>
                    <td data-l={t('When')}>{when(b.created_at)}</td>
                    <td data-l={t('Source')}>{t(b.source === 'bot' ? 'Bot' : 'Panel')}</td>
                    <td className="num" data-l={t('Codes')}>{n(b.codes)}</td>
                    <td className="num" data-l={t('Items')}>{n(b.items)}</td>
                    <td className="num" data-l={t('Size')}><span dir="ltr">{fmtBytes(b.bytes)}</span></td>
                    <td className="num" data-l={t('By')}><code>{b.created_by}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
      {view.state === 'ok' && tab === 'restores' &&
        (view.data.restores.length === 0 ? (
          <Empty title={t('No restores yet')} icon={Upload} />
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{t('When')}</th>
                  <th>{t('Source')}</th>
                  <th>{t('Policy')}</th>
                  <th className="num">{t('Created')}</th>
                  <th className="num">{t('Overwritten')}</th>
                  <th className="num">{t('Skipped')}</th>
                  <th className="num">{t('Stale items')}</th>
                  <th className="num">{t('By')}</th>
                </tr>
              </thead>
              <tbody>
                {view.data.restores.map((r) => (
                  <tr key={r.id}>
                    <td data-l={t('When')}>{when(r.created_at)}</td>
                    <td data-l={t('Source')}>{t(r.source === 'bot' ? 'Bot' : 'Panel')}</td>
                    <td data-l={t('Policy')}>{t(r.policy === 'overwrite' ? 'Replace' : 'Keep')}</td>
                    <td className="num" data-l={t('Created')}>{n(r.codes_created)}</td>
                    <td className="num" data-l={t('Overwritten')}>{n(r.codes_overwritten)}</td>
                    <td className="num" data-l={t('Skipped')}>{n(r.codes_skipped)}</td>
                    <td className="num" data-l={t('Stale items')}>{n(r.items_stale)}</td>
                    <td className="num" data-l={t('By')}><code>{r.created_by}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
    </section>
  )
}

// ── restore ──────────────────────────────────────────────────────────────

type RestoreStage = 'idle' | 'previewing' | 'ready' | 'applying' | 'applied'

// Outcome is one policy's dry run: either its numbers, or why it could not
// be checked (the other side can still be offered).
type Outcome = { data: RestoreView | null; error: string }

function RestoreSection({ onApplied }: { onApplied: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const me = useMe()
  const [stage, setStage] = useState<RestoreStage>('idle')
  const [file, setFile] = useState<File | null>(null)
  const [skip, setSkip] = useState<Outcome | null>(null)
  const [overwrite, setOverwrite] = useState<Outcome | null>(null)
  const [applied, setApplied] = useState<RestoreView | null>(null)
  const [includeAdmins, setIncludeAdmins] = useState(false)
  const [error, setError] = useState('')
  const [inputKey, setInputKey] = useState(0)
  const fileId = useId()

  function reset() {
    setStage('idle')
    setFile(null)
    setSkip(null)
    setOverwrite(null)
    setApplied(null)
    setIncludeAdmins(false)
    setError('')
    setInputKey((k) => k + 1)
  }

  // A preview is a dry run of one specific policy: the numbers for "keep"
  // and "replace" come from two separate runs, fetched together, so each
  // confirm button states exactly what pressing it will do (see api/backup.ts).
  async function pick(f: File | null) {
    if (!f) return
    setFile(f)
    setApplied(null)
    setError('')
    setStage('previewing')
    const [skipRes, overwriteRes] = await Promise.allSettled([backupApi.previewRestore(f, 'skip'), backupApi.previewRestore(f, 'overwrite')])
    const skipOut: Outcome = skipRes.status === 'fulfilled' ? { data: skipRes.value, error: '' } : { data: null, error: describe(skipRes.reason) }
    const overwriteOut: Outcome = overwriteRes.status === 'fulfilled' ? { data: overwriteRes.value, error: '' } : { data: null, error: describe(overwriteRes.reason) }
    setSkip(skipOut)
    setOverwrite(overwriteOut)
    if (!skipOut.data && !overwriteOut.data) {
      setError(skipOut.error || overwriteOut.error)
      setStage('idle')
      setInputKey((k) => k + 1)
    } else {
      setStage('ready')
    }
  }

  async function apply(policy: 'skip' | 'overwrite') {
    if (!file) return
    setStage('applying')
    setError('')
    try {
      const v = await backupApi.applyRestore(file, policy, includeAdmins)
      setApplied(v)
      setSkip(null)
      setOverwrite(null)
      setStage('applied')
      toast('ok', t('Restore applied'))
      onApplied()
    } catch (e) {
      setError(describe(e))
      setStage('ready') // keep the preview and the buttons so the admin can retry or cancel
    }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <Upload /> {t('Restore')}
          </h2>
          <p className="lead">{t('Pick a backup file. Nothing changes until you confirm — the preview is a dry run.')}</p>
        </div>
      </div>

      {(stage === 'idle' || stage === 'previewing') && (
        <div className="bk-file">
          <label className="btn secondary" htmlFor={fileId}>
            <Upload /> {t('Choose a file')}
          </label>
          <input key={inputKey} id={fileId} type="file" accept=".json,application/json" disabled={stage === 'previewing'} onChange={(e) => pick(e.target.files?.[0] ?? null)} />
          {stage === 'previewing' && <span className="bk-file-name">{t('Reading {name}…', { name: file?.name ?? '' })}</span>}
        </div>
      )}
      {stage === 'previewing' && <Skeleton rows={3} />}
      {error && (
        <Notice kind="error">
          {t(error)}{' '}
          {stage === 'idle' && file && (
            <button type="button" className="ghost" onClick={() => pick(file)}>
              {t('Try again')}
            </button>
          )}
        </Notice>
      )}

      {(stage === 'ready' || stage === 'applying') && skip && overwrite && (
        <RestorePreviewCard
          file={file}
          skip={skip}
          overwrite={overwrite}
          includeAdmins={includeAdmins}
          setIncludeAdmins={setIncludeAdmins}
          canAdmins={me.perms.admins}
          busy={stage === 'applying'}
          onConfirm={apply}
          onCancel={reset}
        />
      )}

      {stage === 'applied' && applied && <RestoreAppliedCard v={applied} onDone={reset} />}
    </section>
  )
}

function RestorePreviewCard({
  file,
  skip,
  overwrite,
  includeAdmins,
  setIncludeAdmins,
  canAdmins,
  busy,
  onConfirm,
  onCancel,
}: {
  file: File | null
  skip: Outcome
  overwrite: Outcome
  includeAdmins: boolean
  setIncludeAdmins: (b: boolean) => void
  canAdmins: boolean
  busy: boolean
  onConfirm: (policy: 'skip' | 'overwrite') => void
  onCancel: () => void
}) {
  const { t } = useT()
  // Facts that do not depend on which policy was dry-run (new codes, invalid
  // codes, folders/locks/plans/settings, the file's own meta, the storage
  // channel and its dropped refs, the problems list) are shown once. The
  // overwrite run touches more of the file (it is the only one that visits
  // an existing code's items), so it is preferred as the source when both
  // sides answered; either side alone is still correct for these fields.
  const shared = overwrite.data ?? skip.data!
  const existing = skip.data ? skip.data.codes_skipped : overwrite.data!.codes_overwritten

  return (
    <div className="bk-summary">
      <p className="bk-summary-lead">
        {t('{file}: {total} codes, {fresh} new, {existing} match a code that already exists here.', { file: `\u2068${file?.name ?? ''}\u2069`, total: n(shared.file_codes), fresh: n(shared.codes_created), existing: n(existing) })}
      </p>
      {shared.codes_invalid > 0 && <Notice kind="warn">{t('{n} codes in the file are not valid and will not be restored; see the problems below.', { n: n(shared.codes_invalid) })}</Notice>}
      {shared.storage_adopted && <Notice kind="ok">{t('This file’s storage channel will be adopted, since none is configured yet. The bot still needs to be an admin there.')}</Notice>}
      {shared.refs_elsewhere > 0 && <Notice kind="warn">{t('{n} references have a copy in a channel other than the current storage channel; they were not deleted and become active once that channel is set.', { n: n(shared.refs_elsewhere) })}</Notice>}

      {canAdmins && (
        <label className="switch bk-admins-check" htmlFor="bk-admins">
          <span className="text">
            <span>{t('Also restore the admins list')}</span>
            <span className="hint">{t('Replaces admins’ permissions with the file’s. Ownership never changes.')}</span>
          </span>
          <input id="bk-admins" type="checkbox" role="switch" checked={includeAdmins} disabled={busy} onChange={(e) => setIncludeAdmins(e.target.checked)} />
          <span className="knob" aria-hidden />
        </label>
      )}

      <details className="bk-summary-more">
        <summary>{t('More detail')}</summary>
        <dl className="bk-summary-grid">
          <div>
            <dt>{t('Folders added')}</dt>
            <dd>{n(shared.folders_created)}</dd>
          </div>
          <div>
            <dt>{t('Locks added')}</dt>
            <dd>{n(shared.locks_added)}</dd>
          </div>
          <div>
            <dt>{t('Plans added')}</dt>
            <dd>{n(shared.plans_added)}</dd>
          </div>
          {shared.discounts_set > 0 && (
            <div>
              <dt>{t('Discount codes set')}</dt>
              <dd>{n(shared.discounts_set)}</dd>
            </div>
          )}
          {shared.invitations_added > 0 && (
            <div>
              <dt>{t('Invitations added')}</dt>
              <dd>{n(shared.invitations_added)}</dd>
            </div>
          )}
          <div>
            <dt>{t('Settings set')}</dt>
            <dd>{n(shared.settings_set)}</dd>
          </div>
          <div>
            <dt>{t('File format')}</dt>
            <dd className="ltr">{shared.format}</dd>
          </div>
          <div>
            <dt>{t('Taken on instance')}</dt>
            <dd className="ltr">{shared.file_instance || '—'}</dd>
          </div>
          <div>
            <dt>{t('Same bot token')}</dt>
            <dd>{shared.token_match ? t('Yes') : t('No')}</dd>
          </div>
        </dl>
      </details>

      <Problems items={shared.problems} />

      <div className="bk-confirm">
        <button type="button" className="secondary" onClick={onCancel} disabled={busy}>
          {t('Cancel')}
        </button>
        <div className="bk-confirm-option">
          <button type="button" onClick={() => onConfirm('skip')} disabled={busy || !skip.data}>
            {skip.data ? t('Keep the existing codes ({n} unaffected)', { n: n(skip.data.codes_skipped) }) : t('Keep the existing codes')}
          </button>
          {!skip.data && <p className="bk-confirm-error">{t('Could not check this option: {error}', { error: t(skip.error) })}</p>}
        </div>
        <div className="bk-confirm-option">
          <button type="button" className="danger" onClick={() => onConfirm('overwrite')} disabled={busy || !overwrite.data}>
            {overwrite.data ? t('Replace the existing codes ({n} overwritten)', { n: n(overwrite.data.codes_overwritten) }) : t('Replace the existing codes')}
          </button>
          {overwrite.data ? (
            <p className="hint">
              {t('{items} items change, {stale} of them can never be delivered (another token, no copy in the storage channel), and {via} are delivered from the storage channel.', {
                items: n(overwrite.data.items),
                stale: n(overwrite.data.items_stale),
                via: n(overwrite.data.items_via_storage),
              })}
            </p>
          ) : (
            <p className="bk-confirm-error">{t('Could not check this option: {error}', { error: t(overwrite.error) })}</p>
          )}
        </div>
      </div>
    </div>
  )
}

function RestoreAppliedCard({ v, onDone }: { v: RestoreView; onDone: () => void }) {
  const { t } = useT()
  return (
    <div className="bk-summary">
      <Notice kind="ok">
        {t('Restore applied: {created} created, {overwritten} overwritten, {skipped} left as they were. {items} items, {stale} of them not deliverable.', {
          created: n(v.codes_created),
          overwritten: n(v.codes_overwritten),
          skipped: n(v.codes_skipped),
          items: n(v.items),
          stale: n(v.items_stale),
        })}
      </Notice>
      <Problems items={v.problems} />
      <div className="actions">
        <button type="button" className="secondary" onClick={onDone}>
          {t('Restore another file')}
        </button>
      </div>
    </div>
  )
}

const problemKind: Record<string, string> = {
  code: 'Code',
  folder: 'Folder',
  lock: 'Lock',
  plan: 'Plan',
  setting: 'Setting',
  admin: 'Admin',
  storage: 'Storage',
}

function Problems({ items }: { items: RestoreProblem[] }) {
  const { t } = useT()
  if (items.length === 0) return null
  return (
    <ul className="bk-problems">
      {items.map((p, i) => (
        <li key={i}>
          <span className="pill kind">{t(problemKind[p.kind] ?? p.kind)}</span>
          <code>{p.ref}</code>
          <span className="reason">{reasonText(p.reason, t, 'Not restored')}</span>
        </li>
      ))}
    </ul>
  )
}
