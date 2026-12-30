import { useCallback, useEffect, useRef, useState } from 'react'
import { AlertTriangle, Check, CheckCircle2, Eye, Inbox, Send, X } from 'lucide-react'
import { UploadError, uploadsApi, type ApproveResult, type UploadList, type UploadRequest, type UploadStatus } from '../../api/uploads'
import { EmojiText } from '@kit/emoji'
import { useT } from '@kit/i18n'
import { describe, Link, n } from '@kit/lib'
import { Chip, Empty, Notice, Skeleton, useToast } from '@kit/ui'
import { age, dateTime, kindIcon, kindLabel, reasonLabel, REASONS, sizeText } from './format'

type T = (key: string, params?: Record<string, string | number>) => string

type Strip = { kind: 'ok' | 'warn'; text: string; slug?: string; warns: string[] } | null

// What a refusal means to the admin, by the API's stable reason.
function refusal(e: unknown, t: T): string {
  if (e instanceof UploadError) {
    switch (e.reason) {
      case 'blocked':
        return t('The bot cannot message you yet. Open the bot in Telegram, press the start button, then try again.')
      case 'gone':
        return t('This file was removed when the request was rejected.')
      case 'wrong_token':
        return t('This file was received under a different bot token and cannot be sent.')
      case 'not_found':
        return t('This request no longer exists.')
      case 'not_available':
        return t('Sending files is not available on this host.')
      case 'send_failed':
        return t('Telegram could not deliver the file. Try again in a moment.')
    }
  }
  return t(describe(e))
}

// The reject confirm: says plainly that rejection is final.
function RejectDialog({ row, onConfirm, onClose }: { row: UploadRequest | null; onConfirm: (reason: string) => void; onClose: () => void }) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  const [reason, setReason] = useState('')
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (row && !d.open) {
      setReason('')
      d.showModal()
    }
    if (!row && d.open) d.close()
  }, [row])
  return (
    <dialog ref={ref} className="up-dialog" onClose={onClose} aria-labelledby="up-reject-title">
      <h2 id="up-reject-title">{t('Reject this file?')}</h2>
      {row && (
        <p className="up-who-line">
          {t('From {who}', { who: row.name || (row.username ? '@' + row.username : String(row.telegram_id)) })} · {kindLabel(row.kind, t)}
        </p>
      )}
      <p className="up-final">{t('Rejecting is final: the file is removed from the bot and can never be approved. If it was a mistake, the sender has to send it again. Their daily allowance for today is not given back.')}</p>
      <label className="field">
        <span className="field-label">{t('Reason (the sender is told)')}</span>
        <select value={reason} onChange={(e) => setReason(e.target.value)}>
          {REASONS.map((r) => (
            <option key={r} value={r}>
              {reasonLabel(r, t)}
            </option>
          ))}
        </select>
      </label>
      <div className="actions">
        <button type="button" className="secondary" autoFocus onClick={onClose}>
          {t('Cancel')}
        </button>
        <button type="button" className="danger solid" onClick={() => onConfirm(reason)}>
          {t('Reject and remove the file')}
        </button>
      </div>
    </dialog>
  )
}

function Row({
  r,
  busy,
  seen,
  onPreview,
  onApprove,
  onReject,
}: {
  r: UploadRequest
  busy: boolean
  seen: boolean
  onPreview: () => void
  onApprove: () => void
  onReject: () => void
}) {
  const { t, lang } = useT()
  const [open, setOpen] = useState(false)
  const Icon = kindIcon(r.kind)
  const long = r.caption.length > 160 || r.caption.split('\n').length > 3
  const pending = r.status === 'pending'
  const warnId = `up-foreign-${r.id}`
  return (
    <article className="card up-row" data-up-row={r.id} tabIndex={-1} aria-busy={busy}>
      <div className="up-top">
        <span className={'row-ico ' + (pending ? 'violet' : r.status === 'approved' ? 'ok' : 'danger')} aria-hidden>
          <Icon />
        </span>
        <div className="up-main">
          <div className="up-who">
            <strong className={r.name ? '' : 'muted'}>{r.name || t('No name')}</strong>
            {r.username && <bdi dir="ltr">@{r.username}</bdi>}
            <bdi dir="ltr" className="up-id">
              {r.telegram_id}
            </bdi>
          </div>
          <div className="up-head">
            <span className="up-kind">{kindLabel(r.kind, t)}</span>
            <span className="up-size">{sizeText(r.size, t)}</span>
            <time className="muted" dateTime={r.created_at} title={dateTime(r.created_at, lang)}>
              {t('Sent {age}', { age: age(r.created_at) })}
            </time>
          </div>
        </div>
        {!pending && <span className={'pill ' + (r.status === 'approved' ? 'ok' : 'off')}>{r.status === 'approved' ? t('Approved') : t('Rejected')}</span>}
        {pending && seen && <span className="pill ok"><Check aria-hidden /> {t('You looked at it')}</span>}
      </div>
      {r.caption && (
        <>
          <p className={'up-caption' + (open ? ' open' : '')} dir="auto">
            <EmojiText text={r.caption} spans={r.emoji} />
          </p>
          {long && (
            <button type="button" className="ghost up-more" aria-expanded={open} onClick={() => setOpen(!open)}>
              {open ? t('Show less') : t('Show the whole caption')}
            </button>
          )}
        </>
      )}
      {pending && r.foreign_token && (
        <div className="notice notice-warn up-foreign" id={warnId}>
          <AlertTriangle aria-hidden />
          <div>{t('This file was sent with a different bot token, so it cannot be sent or approved. You can only reject it.')}</div>
        </div>
      )}
      {pending ? (
        <div className="up-actions">
          <button type="button" className="up-approve" disabled={busy || r.foreign_token} aria-describedby={r.foreign_token ? warnId : undefined} onClick={onApprove}>
            <Check aria-hidden /> {t('Approve')}
          </button>
          {r.can_preview && !r.foreign_token && (
            <button type="button" className="secondary" disabled={busy} onClick={onPreview}>
              <Eye aria-hidden /> {t('Send to me')}
            </button>
          )}
          <button type="button" className="danger up-reject" disabled={busy} onClick={onReject}>
            <X aria-hidden /> {t('Reject')}
          </button>
        </div>
      ) : (
        <div className="up-decided">
          {r.status === 'approved' ? (
            <>
              {r.code_slug && (
                <Link to={`/codes/${encodeURIComponent(r.code_slug)}`} className="up-codelink">
                  {t('View the code')} <bdi dir="ltr">{r.code_slug}</bdi>
                </Link>
              )}
              <span className="muted small">{t('Approved by admin {id}, {date}', { id: n(r.decided_by ?? 0, { useGrouping: false }), date: dateTime(r.decided_at, lang) })}</span>
            </>
          ) : (
            <>
              <span>{t('Reason: {reason}', { reason: reasonLabel(r.reason, t) })}</span>
              <span className="muted small">{t('Rejected by admin {id}, {date}', { id: n(r.decided_by ?? 0, { useGrouping: false }), date: dateTime(r.decided_at, lang) })}</span>
              <span className="muted small">{t('The file was removed when it was rejected.')}</span>
            </>
          )}
          {r.can_preview && (
            <button type="button" className="secondary" disabled={busy} onClick={onPreview}>
              <Eye aria-hidden /> {t('Send to me')}
            </button>
          )}
        </div>
      )}
    </article>
  )
}

export function Queue({ onWaiting, canSettings, openSettings }: { onWaiting: (n: number) => void; canSettings: boolean; openSettings: () => void }) {
  const { t, lang } = useT()
  const toast = useToast()
  const [status, setStatus] = useState<UploadStatus>('pending')
  const [meta, setMeta] = useState({ enabled: true, total: 0 })
  const [items, setItems] = useState<UploadRequest[]>([])
  const [next, setNext] = useState('')
  const [load, setLoad] = useState<'loading' | 'ok' | 'error'>('loading')
  const [err, setErr] = useState('')
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(0)
  const [seen, setSeen] = useState<Set<number>>(new Set())
  const [asking, setAsking] = useState<UploadRequest | null>(null)
  const [strip, setStrip] = useState<Strip>(null)
  const [focusId, setFocusId] = useState<number | 'head' | null>(null)
  const head = useRef<HTMLHeadingElement>(null)
  const seq = useRef(0)

  const fetchFirst = useCallback(async () => {
    const my = ++seq.current
    setLoad('loading')
    try {
      const r: UploadList = await uploadsApi.list(status)
      if (my !== seq.current) return
      setItems(r.items)
      setNext(r.next)
      setMeta({ enabled: r.enabled, total: r.pending_total })
      onWaiting(r.pending_total)
      setLoad('ok')
    } catch (e) {
      if (my !== seq.current) return
      setErr(describe(e))
      setLoad('error')
    }
  }, [status, onWaiting])
  useEffect(() => {
    void fetchFirst()
  }, [fetchFirst])

  // Move focus to the row that took the decided row's place.
  useEffect(() => {
    if (focusId === null) return
    const el = focusId === 'head' ? head.current : document.querySelector<HTMLElement>(`[data-up-row="${focusId}"]`)
    el?.focus()
    setFocusId(null)
  }, [focusId, items])

  async function loadMore() {
    setMore(true)
    try {
      const r = await uploadsApi.list(status, next)
      setItems((cur) => [...cur, ...r.items.filter((x) => !cur.some((c) => c.id === x.id))])
      setNext(r.next)
      setMeta({ enabled: r.enabled, total: r.pending_total })
      onWaiting(r.pending_total)
    } catch (e) {
      toast('error', refusal(e, t))
    } finally {
      setMore(false)
    }
  }

  // The row leaves the list; focus goes to its neighbour.
  function leave(id: number) {
    const i = items.findIndex((x) => x.id === id)
    const neighbour = items[i + 1] ?? items[i - 1]
    setItems((cur) => cur.filter((x) => x.id !== id))
    setFocusId(neighbour ? neighbour.id : 'head')
    if (status === 'pending') {
      const total = Math.max(0, meta.total - 1)
      setMeta((m) => ({ ...m, total }))
      onWaiting(total)
    }
  }

  function decidedBy(e: UploadError): string {
    const who = e.request?.decided_by ? t('admin {id}', { id: n(e.request.decided_by, { useGrouping: false }) }) : t('someone')
    return t('{who} has already {state} this request.', { who, state: e.request?.status === 'approved' ? t('approved') : t('rejected') })
  }

  async function approve(r: UploadRequest) {
    setBusy(r.id)
    try {
      const res: ApproveResult = await uploadsApi.approve(r.id)
      const warns: string[] = []
      if (!res.notified) warns.push(t('The sender could not be told (they may have blocked the bot).'))
      if (res.archive === 'failed') warns.push(t('The copy into the storage channel failed. The code is made; run a sync from the backup page later.'))
      setStrip({ kind: warns.length ? 'warn' : 'ok', text: t('Approved. The code {slug} was created.', { slug: res.code.slug }), slug: res.code.slug, warns })
      toast('ok', t('Request approved'))
      leave(r.id)
    } catch (e) {
      if (e instanceof UploadError && e.reason === 'already_decided') {
        toast('error', decidedBy(e))
        void fetchFirst()
      } else {
        toast('error', refusal(e, t))
        if (e instanceof UploadError && e.reason === 'not_found') void fetchFirst()
      }
    } finally {
      setBusy(0)
    }
  }

  async function reject(r: UploadRequest, reason: string) {
    setAsking(null)
    setBusy(r.id)
    try {
      const res = await uploadsApi.reject(r.id, reason)
      setStrip({ kind: res.notified ? 'ok' : 'warn', text: t('Rejected and the file was removed.'), warns: res.notified ? [] : [t('The sender could not be told (they may have blocked the bot).')] })
      leave(r.id)
    } catch (e) {
      if (e instanceof UploadError && e.reason === 'already_decided') {
        toast('error', decidedBy(e))
        void fetchFirst()
      } else {
        toast('error', refusal(e, t))
        if (e instanceof UploadError && e.reason === 'not_found') void fetchFirst()
      }
    } finally {
      setBusy(0)
    }
  }

  async function preview(r: UploadRequest) {
    setBusy(r.id)
    try {
      await uploadsApi.sendMe(r.id)
      setSeen((cur) => new Set(cur).add(r.id))
      toast('ok', t('The file was sent to your chat in Telegram.'))
    } catch (e) {
      const text = refusal(e, t)
      if (e instanceof UploadError && e.reason === 'blocked') setStrip({ kind: 'warn', text, warns: [] })
      else toast('error', text)
    } finally {
      setBusy(0)
    }
  }

  const tabs: { id: UploadStatus; label: string }[] = [
    { id: 'pending', label: t('Waiting') },
    { id: 'approved', label: t('Approved') },
    { id: 'rejected', label: t('Rejected') },
  ]

  return (
    <>
      {load === 'ok' && !meta.enabled && (
        <Notice kind="warn">
          <strong>{t('Uploads are off')}</strong>
          <div>{t('Users cannot send files right now. Requests already in the queue stay here until you decide.')}</div>
          {canSettings ? (
            <button type="button" className="secondary up-inline-btn" onClick={openSettings}>
              {t('Go to the switch')}
            </button>
          ) : (
            <div className="muted small">{t('Ask the bot owner to turn it on in the settings.')}</div>
          )}
        </Notice>
      )}

      <div className="chips" role="group" aria-label={t('Review queue')}>
        {tabs.map((x) => (
          <Chip key={x.id} pressed={status === x.id} count={x.id === 'pending' && meta.total > 0 ? n(meta.total) : undefined} onClick={() => (setStatus(x.id), setStrip(null))}>
            {x.label}
          </Chip>
        ))}
      </div>

      <div aria-live="polite" role="status">
        {strip && (
          <div className={'notice notice-' + strip.kind}>
            <Check aria-hidden />
            <div className="up-strip">
              <strong>{strip.text}</strong>
              {strip.slug && (
                <Link to={`/codes/${encodeURIComponent(strip.slug)}`} className="up-codelink">
                  {t('View the code')} <bdi dir="ltr">{strip.slug}</bdi>
                </Link>
              )}
              {strip.warns.map((w) => (
                <div key={w}>{w}</div>
              ))}
              <button type="button" className="ghost" onClick={() => setStrip(null)}>
                {t('Close this message')}
              </button>
            </div>
          </div>
        )}
      </div>

      {status === 'pending' && load === 'ok' && items.length > 0 && <p className="up-lead">{t('Look at the file with “Send to me” before approving. There is no approve-all: every file is checked one by one.')}</p>}

      <h2 className="up-list-title" tabIndex={-1} ref={head}>
        {tabs.find((x) => x.id === status)?.label}
        {load === 'ok' && status === 'pending' && meta.total > 0 && <span className="muted small"> · {t('{n} waiting', { n: n(meta.total) })}</span>}
      </h2>

      {load === 'loading' && <Skeleton rows={5} />}
      {load === 'error' && (
        <Notice kind="error">
          {t(err)}{' '}
          <button type="button" className="ghost" onClick={() => void fetchFirst()}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {load === 'ok' && items.length === 0 && (
        <Empty title={status === 'pending' ? t('The queue is empty') : t('Nothing here')} icon={status === 'pending' ? CheckCircle2 : Inbox}>
          <p className="muted small">
            {status === 'pending' ? t('Every file has been decided. New ones show up here as users send them.') : status === 'approved' ? t('Nothing has been approved yet.') : t('Nothing has been rejected yet.')}
          </p>
        </Empty>
      )}
      {load === 'ok' && items.length > 0 && (
        <div className="up-list" lang={lang}>
          {items.map((r) => (
            <Row key={r.id} r={r} busy={busy === r.id} seen={seen.has(r.id)} onPreview={() => void preview(r)} onApprove={() => void approve(r)} onReject={() => setAsking(r)} />
          ))}
        </div>
      )}
      {load === 'ok' && next && (
        <div className="up-loadmore">
          <button type="button" className="secondary" disabled={more} onClick={() => void loadMore()}>
            {more ? <Send aria-hidden /> : null} {t('Load more files')}
          </button>
        </div>
      )}

      <RejectDialog row={asking} onConfirm={(reason) => asking && void reject(asking, reason)} onClose={() => setAsking(null)} />
    </>
  )
}
