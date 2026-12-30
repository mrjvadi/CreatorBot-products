import { useState } from 'react'
import { History, Square } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Link, describe, n } from '@kit/lib'
import { Confirm, Notice, useToast } from '@kit/ui'
import { intakeApi, type ImportJob, type ImportReason, type ImportState } from '../../api/intake'

const STATES: Record<ImportState, { label: string; tone: string }> = {
  running: { label: 'Importing', tone: 'info' },
  done: { label: 'Finished', tone: 'ok' },
  cancelled: { label: 'Cancelled', tone: 'warn' },
  failed: { label: 'Stopped', tone: 'off' },
}

const REASONS: Record<Exclude<ImportReason, ''>, string> = {
  not_a_channel: 'This chat is not a channel; only channels can be imported.',
  bot_not_admin: 'The bot is not an admin of this channel.',
  user_not_admin: 'You are not an admin of this channel. Only its own admins can import its files.',
  protected: 'This channel protects its content, so posts cannot be forwarded.',
  lost_access: 'The bot lost access while importing. Check that it is still an admin of the channel and the storage channel.',
  unreachable: 'Telegram did not answer. Try again in a little while.',
  no_permission: 'Your permission to manage codes was removed.',
}

export function JobCard({ job, onChanged }: { job: ImportJob; onChanged: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const percent = job.total > 0 ? Math.round((job.read / job.total) * 100) : 0
  const state = STATES[job.state]

  async function cancel() {
    setAsking(false)
    setBusy(true)
    try {
      await intakeApi.cancel(job.id)
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
      onChanged()
    }
  }

  return (
    <section className="card" aria-live="polite">
      <div className="card-head">
        <div>
          <h2>
            <History /> {job.state === 'running' ? t('Current import') : t('Last import')}
          </h2>
          <p className="lead">
            <bdi>{job.title || job.source}</bdi> · {t('posts {a} to {b}', { a: n(job.first), b: n(job.last) })}
          </p>
        </div>
        <span className={'pill ' + state.tone}>{t(state.label)}</span>
      </div>
      <div className={'progress' + (job.state === 'done' ? ' ok' : '')} role="progressbar" aria-valuemin={0} aria-valuemax={job.total} aria-valuenow={job.read} aria-label={t('Messages read')}>
        <i style={{ width: `${percent}%` }} />
      </div>
      <p className="hint">{t('{a} of {b} messages read', { a: n(job.read), b: n(job.total) })}</p>
      <Counts job={job} />
      {job.reason !== '' && <Notice kind="error">{t(REASONS[job.reason])}</Notice>}
      {job.state === 'cancelled' && <p className="hint">{t('No code was made from a cancelled import.')}</p>}
      {job.state === 'running' && (
        <button type="button" className="secondary in-action" disabled={busy} onClick={() => setAsking(true)}>
          <Square /> {t('Cancel import')}
        </button>
      )}
      {job.state === 'done' && job.codes > 0 && <Link to="/codes" className="btn secondary in-action">{t('See the codes')}</Link>}
      <Confirm
        open={asking}
        title={t('Cancel this import?')}
        body={t('No code is made from the posts read so far.')}
        confirmLabel={t('Cancel import')}
        onConfirm={cancel}
        onClose={() => setAsking(false)}
      />
    </section>
  )
}

function Counts({ job }: { job: ImportJob }) {
  const { t } = useT()
  const items = [
    { label: job.state === 'done' ? 'Imported posts' : 'Files found', value: job.state === 'done' ? job.imported : job.found },
    { label: 'Skipped posts', value: job.skipped },
    { label: 'Not read', value: job.failed },
    { label: 'Codes made', value: job.codes },
  ]
  return (
    <dl className="in-counts">
      {items.map((x) => (
        <div key={x.label}>
          <dt>{t(x.label)}</dt>
          <dd>{n(x.value)}</dd>
        </div>
      ))}
    </dl>
  )
}
