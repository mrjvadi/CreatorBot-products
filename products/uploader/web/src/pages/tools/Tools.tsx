import { useState } from 'react'
import { Download, Hourglass, Layers, RotateCcw, ShieldCheck, Trash2 } from 'lucide-react'
import { toolsApi, type ToolsView } from '../../api/discovery'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, StatTile, useToast } from '@kit/ui'
import './tools.css'

// Bulk tools. Each one is a card with a typed confirmation: the phrase carries
// the number of rows it will touch, and the server checks it against the
// current count. Every run is written to the audit log.
export function ToolsPage() {
  const { t } = useT()
  const [v, reload, setV] = useLoad(() => toolsApi.get(), [])
  return (
    <div className="page-stack">
      <PageHead title={t('Bulk tools')} sub={t('Change every code at once. Each action asks you to type a phrase and is written to the audit log.')} />
      {v.state === 'loading' && <Skeleton rows={4} />}
      {v.state === 'error' && (
        <Notice kind="error">
          {t(v.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {v.state === 'ok' && <Tools v={v.data} reload={reload} setV={setV} />}
    </div>
  )
}

function Tools({ v, reload }: { v: ToolsView; reload: () => void; setV: (d: ToolsView) => void }) {
  const { t } = useT()
  const me = useMe()
  const [seconds, setSeconds] = useState('30')
  const validSeconds = /^\d+$/.test(seconds) && Number(seconds) <= v.max_autodelete_seconds
  return (
    <>
      <div className="tiles">
        <StatTile icon={Layers} label={t('Codes')} value={n(v.codes)} />
        <StatTile icon={Download} tone="teal" label={t('Downloads counted toward limits')} value={n(v.counted_deliveries)} />
      </div>
      <div className="tl-grid">
        <Tool icon={ShieldCheck} title={t('Forward lock')} text={t('Turn the forward and save lock on or off for every code.')} phrase={v.phrases.protect} disabled={v.codes === 0}
          actions={[
            { label: t('Turn on for all'), run: (c) => toolsApi.protect(true, c) },
            { label: t('Turn off for all'), run: (c) => toolsApi.protect(false, c), secondary: true },
          ]} onDone={reload} />
        <Tool icon={Hourglass} title={t('Auto-delete')} text={t('Delete the delivered files from the chat after some seconds, on every code. 0 turns it off.')} phrase={v.phrases.autodelete} disabled={v.codes === 0}
          extra={
            <label className="field">
              <span className="field-label">{t('Seconds (0 to 172800)')}</span>
              <input className="ltr" inputMode="numeric" value={seconds} onChange={(e) => setSeconds(e.target.value.replace(/[۰-۹٠-٩]/g, (digit) => String('۰۱۲۳۴۵۶۷۸۹٠١٢٣٤٥٦٧٨٩'.indexOf(digit) % 10)).replace(/\D/g, ''))} style={{ maxWidth: 140 }} />
            </label>
          }
          actions={[{ label: t('Apply to all'), run: (c) => toolsApi.autodelete(Number(seconds), c), disabled: !validSeconds }]} onDone={reload} />
        {me.perms.users && (
          <Tool icon={RotateCcw} title={t('Reset everyone\'s downloads')} text={t('Everybody gets their per-person download limit back. The delivery history and the statistics stay.')} phrase={v.phrases.reset_downloads} disabled={v.counted_deliveries === 0}
            actions={[{ label: t('Reset all downloads'), run: (c) => toolsApi.resetDownloads(c) }]} onDone={reload} />
        )}
      </div>
      <Tool icon={Trash2} danger title={t('Delete every code')} text={t('Removes all codes and their files from the bot for good. This cannot be undone.')} phrase={v.phrases.delete_all} disabled={v.codes === 0}
        actions={[{ label: t('Delete all codes'), run: (c) => toolsApi.deleteAll(c), danger: true }]} onDone={reload} />
    </>
  )
}

type Act = { label: string; run: (confirm: string) => Promise<{ changed: number }>; danger?: boolean; disabled?: boolean; secondary?: boolean }

function Tool({ icon: Icon, title, text, phrase, actions, extra, danger, disabled, onDone }: { icon: typeof Trash2; title: string; text: string; phrase: string; actions: Act[]; extra?: React.ReactNode; danger?: boolean; disabled?: boolean; onDone: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const match = typed.trim().replace(/\s+/g, ' ').toLowerCase() === phrase.toLowerCase()
  async function go(a: Act) {
    setBusy(true)
    setError('')
    try {
      const r = await a.run(typed)
      toast('ok', t('Done: {n} changed', { n: r.changed }))
      setTyped('')
      onDone()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={'card tl-card' + (danger ? ' danger-zone' : '')}>
      <div className="card-head">
        <div className="tl-title">
          <span className={'row-ico' + (danger ? ' danger' : '')} aria-hidden><Icon /></span>
          <div>
            <h2>{title}</h2>
            <p className="lead">{text}</p>
          </div>
        </div>
      </div>
      {disabled ? (
        <p className="muted small">{t('Nothing to change right now.')}</p>
      ) : (
        <>
          {extra}
          <label className="field">
            <span className="field-label">{t('To confirm, type')} <code className="ltr">{phrase}</code></span>
            <input className="ltr" dir="ltr" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={phrase} />
          </label>
          {error && <Notice kind="error">{t(error)}</Notice>}
          <div className="tl-actions">
            {actions.map((a) => (
              <button key={a.label} type="button" className={a.danger ? 'danger solid' : a.secondary ? 'secondary' : ''} disabled={!match || busy || a.disabled} onClick={() => go(a)}>
                {a.label}
              </button>
            ))}
          </div>
        </>
      )}
    </section>
  )
}
