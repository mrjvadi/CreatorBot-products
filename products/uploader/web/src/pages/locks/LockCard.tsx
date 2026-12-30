import { useState } from 'react'
import { Link2, Lock, LockOpen, Megaphone, Pencil, RotateCcw, Trash2, Users } from 'lucide-react'
import { locksApi, type LibLock } from '../../api/locks'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Progress } from '@kit/chart'
import { createReportApi, LimitsBlock, useLimits } from '@kit/report'
import { Confirm, Field, Switch, useToast } from '@kit/ui'
import { call } from '../../api'
import { REPORTS_PATH } from '../lock-reports/path'
import { FormDialog } from './Dialog'

const reports = createReportApi(call)
const subjectOf = (l: LibLock) => `lock:${l.id}`

// One lock of the library: what it is, how it is doing, and every action on it.
export function LockCard({ lock, maxTitle, onChanged, onRemoved }: { lock: LibLock; maxTitle: number; onChanged: (l: LibLock) => void; onRemoved: (id: number) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [resetting, setResetting] = useState(false)
  const isChat = lock.kind === 'chat'
  const capped = lock.member_cap > 0

  async function patch(p: Parameters<typeof locksApi.patch>[1], done?: string) {
    setBusy(true)
    try {
      onChanged(await locksApi.patch(lock.id, p))
      if (done) toast('ok', t(done))
      return true
    } catch (e) {
      toast('error', t(describe(e)))
      return false
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    setRemoving(false)
    setBusy(true)
    try {
      await locksApi.remove(lock.id)
      onRemoved(lock.id)
      toast('ok', t('Deleted'))
    } catch (e) {
      toast('error', t(describe(e)))
      setBusy(false)
    }
  }

  const name = lock.title || (isChat ? String(lock.chat_id) : lock.url)
  const KindIcon = !isChat ? Link2 : lock.active ? Megaphone : LockOpen

  return (
    <section className={'card lk-card' + (lock.active ? '' : ' off')} aria-label={name}>
      <div className="lk-head">
        <span className={'row-ico' + (lock.active ? '' : ' off')} aria-hidden>
          <KindIcon />
        </span>
        <div className="grow">
          <div className="lk-title">
            <bdi>{name}</bdi>
          </div>
          <div className="lk-meta">
            {!isChat && <span className="pill info">{t('Link button')}</span>}
            {isChat && lock.mode === 'mandatory' && (
              <span className="pill accent">
                <Lock /> {t('Mandatory')}
              </span>
            )}
            {isChat && lock.mode === 'optional' && <span className="pill violet">{t('Optional')}</span>}
            {!lock.active && lock.off_reason === 'cap' && <span className="pill warn">{t('Cap reached')}</span>}
            <code>{isChat ? lock.chat_id : lock.url}</code>
          </div>
        </div>
        <div className="lk-tools">
          <Switch compact checked={lock.active} disabled={busy} onChange={(v) => patch({ active: v }, v ? 'Switched on' : 'Switched off')} label={lock.active ? t('On') : t('Off')} />
          <button type="button" className="ghost icon" disabled={busy} onClick={() => setEditing(true)} aria-label={t('Edit') + ' ' + name} title={t('Edit')}>
            <Pencil />
          </button>
          {isChat && capped && (
            <button type="button" className="ghost icon" disabled={busy} onClick={() => setResetting(true)} aria-label={t('Reset count') + ' ' + name} title={t('Reset count')}>
              <RotateCcw />
            </button>
          )}
          <button type="button" className="ghost icon" disabled={busy} onClick={() => setRemoving(true)} aria-label={t('Delete') + ' ' + name} title={t('Delete')}>
            <Trash2 />
          </button>
        </div>
      </div>

      {isChat && (
        <>
          {capped ? (
            <div className="lk-cap">
              <Progress
                value={lock.joins}
                max={lock.member_cap}
                tone={lock.off_reason === 'cap' ? 'ok' : 'accent'}
                auto={lock.off_reason !== 'cap'}
                ariaLabel={t('Member cap progress')}
                label={t('{a} of {b} new members', { a: n(lock.joins), b: n(lock.member_cap) })}
                valueText={n(Math.round(lock.progress * 100)) + '%'}
              />
            </div>
          ) : (
            <p className="muted small lk-note">{t('No member cap. {n} joined since this lock was added.', { n: n(lock.joins) })}</p>
          )}
          {lock.off_reason === 'cap' && !lock.active && <p className="muted small lk-note">{t('The cap was reached, so this lock switched itself off. Raise the cap or reset the count, then switch it on.')}</p>}

          <dl className="lk-stats">
            <Num label={t('Sent here')} v={lock.stats?.sent ?? 0} />
            <Num label={t('Joined')} v={lock.stats?.joined ?? 0} />
            <Num label={t('Still inside')} v={lock.stats?.inside ?? 0} />
            <Num label={t('Left')} v={lock.stats?.left ?? 0} />
            {lock.join_request && <Num label={t('Requests')} v={lock.requests} />}
          </dl>

          <Switch checked={lock.join_request} disabled={busy} onChange={(v) => patch({ join_request: v }, 'Saved')} label={t('A join request is enough')} hint={t('Only for a private chat where this bot is an admin that may invite users.')} />
          {lock.join_request && <p className="muted small lk-note">{t('Telegram does not report a declined or withdrawn request, so that person keeps passing.')}</p>}

          <div className="lk-foot">
            <span className="muted small">
              <Users /> {lock.usage > 0 ? t('Also required by {n} code(s) on their own.', { n: n(lock.usage) }) : t('No code requires this chat on its own.')}
            </span>
            <div className="seg" role="group" aria-label={t('Mode')}>
              <button type="button" aria-pressed={lock.mode === 'mandatory'} disabled={busy} onClick={() => lock.mode !== 'mandatory' && patch({ mode: 'mandatory' }, 'Saved')}>
                {t('Mandatory')}
              </button>
              <button type="button" aria-pressed={lock.mode === 'optional'} disabled={busy} onClick={() => lock.mode !== 'optional' && patch({ mode: 'optional' }, 'Saved')}>
                {t('Optional')}
              </button>
            </div>
          </div>
        </>
      )}

      {editing && (
        <EditLock
          lock={lock}
          maxTitle={maxTitle}
          busy={busy}
          onClose={() => setEditing(false)}
          onSave={async (p, saveLimits) => {
            if (!(await patch(p, 'Saved'))) return
            try {
              await saveLimits()
              setEditing(false)
            } catch (e) {
              toast('error', t(describe(e)))
            }
          }}
          onRestart={async () => {
            try {
              await reports.restart(subjectOf(lock))
              toast('ok', t('Saved'))
              setEditing(false)
            } catch (e) {
              toast('error', t(describe(e)))
            }
          }}
        />
      )}
      <Confirm
        open={removing}
        title={t('Delete this lock?')}
        body={t('The lock is removed from every code it applies to. The numbers of people who joined are kept.')}
        confirmLabel={t('Delete')}
        onConfirm={remove}
        onClose={() => setRemoving(false)}
      />
      <Confirm
        open={resetting}
        title={t('Reset the count?')}
        body={t('New members are counted from now on. People counted so far no longer count toward the cap.')}
        confirmLabel={t('Reset count')}
        onConfirm={async () => {
          setResetting(false)
          await patch({ reset_progress: true }, 'Count reset')
        }}
        onClose={() => setResetting(false)}
      />
    </section>
  )
}

function Num({ label, v }: { label: string; v: number }) {
  return (
    <div className="lk-num">
      <dt>{label}</dt>
      <dd>{n(v)}</dd>
    </div>
  )
}

function EditLock({
  lock,
  maxTitle,
  busy,
  onClose,
  onSave,
  onRestart,
}: {
  lock: LibLock
  maxTitle: number
  busy: boolean
  onClose: () => void
  onSave: (p: { title?: string; url?: string; member_cap?: number }, saveLimits: () => Promise<void>) => void
  onRestart: () => void
}) {
  const { t } = useT()
  // Null while the reports are switched off or this lock has no running one.
  const limits = useLimits(reports, subjectOf(lock))
  const [title, setTitle] = useState(lock.title)
  const [url, setUrl] = useState(lock.url)
  const [cap, setCap] = useState(lock.member_cap > 0 ? String(lock.member_cap) : '')
  const isChat = lock.kind === 'chat'
  const capN = cap.trim() === '' ? 0 : Number(cap)
  const capOK = Number.isInteger(capN) && capN >= 0
  const urlOK = url.trim() === '' ? isChat : /^(https:\/\/|tg:\/\/)\S+$/.test(url.trim())
  return (
    <FormDialog
      open
      title={t('Edit lock')}
      submitLabel={t('Save')}
      busy={busy}
      canSubmit={capOK && urlOK && title.length <= maxTitle}
      onClose={onClose}
      onSubmit={() => onSave({ title: title.trim(), url: url.trim(), ...(isChat ? { member_cap: capN } : {}) }, limits.save)}
    >
      <Field label={t('Button title')} hint={t('{a} of {b} characters', { a: n(title.length), b: n(maxTitle) })}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={maxTitle} />
      </Field>
      <Field label={t('Join link')} hint={isChat ? t('https://t.me/… or tg://. Leave empty to keep the current one.') : t('https://… or tg://')}>
        <input className="ltr" inputMode="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://t.me/…" aria-invalid={!urlOK} />
      </Field>
      {isChat && (
        <Field label={t('Member cap')} hint={t('Switch off after this many new members. Empty: no cap.')}>
          <input type="number" min={0} inputMode="numeric" value={cap} onChange={(e) => setCap(e.target.value)} aria-invalid={!capOK} style={{ maxWidth: 180 }} />
        </Field>
      )}
      <LimitsBlock limits={limits} base={REPORTS_PATH} onRestart={onRestart} members={false} />
    </FormDialog>
  )
}
