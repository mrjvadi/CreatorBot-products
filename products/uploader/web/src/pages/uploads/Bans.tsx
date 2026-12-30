import { useState } from 'react'
import { ShieldCheck, ShieldOff } from 'lucide-react'
import { UploadError, uploadsApi, type UploadBan } from '../../api/uploads'
import type { Loaded } from '@kit/lib'
import { useT, } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Confirm, Empty, Field, Notice, Skeleton, useToast } from '@kit/ui'
import { dateTime } from './format'

export function Bans({ data, reload }: { data: Loaded<{ bans: UploadBan[] }>; reload: () => void }) {
  const { t, lang } = useT()
  const toast = useToast()
  const [id, setId] = useState('')
  const [reason, setReason] = useState('')
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<UploadBan | null>(null)
  const idV = /^\d{1,15}$/.test(id.trim()) && Number(id) > 0 ? Number(id) : null

  async function add() {
    setTouched(true)
    if (idV === null) return
    setBusy(true)
    try {
      await uploadsApi.ban(idV, reason.trim())
      toast('ok', t('Blocked'))
      setId('')
      setReason('')
      setTouched(false)
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function remove(b: UploadBan) {
    setAsking(null)
    try {
      await uploadsApi.unban(b.telegram_id)
      toast('ok', t('Block removed'))
    } catch (e) {
      toast(e instanceof UploadError && e.status === 404 ? 'ok' : 'error', e instanceof UploadError && e.status === 404 ? t('That block was already removed.') : t(describe(e)))
    }
    reload()
  }

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Block someone from sending files')}</h2>
            <p className="lead">{t('Blocking stops only sending files. The person still uses the bot, and requests they already have in the queue are left alone.')}</p>
          </div>
        </div>
        <form
          className="up-ban-form"
          onSubmit={(e) => {
            e.preventDefault()
            void add()
          }}
        >
          <Field label={t('Telegram numeric id')}>
            <input inputMode="numeric" dir="ltr" value={id} aria-invalid={touched && idV === null} onChange={(e) => setId(e.target.value)} />
            {touched && idV === null && <span className="up-err">{t('Enter the numeric Telegram id, digits only.')}</span>}
          </Field>
          <Field label={t('Reason (optional, up to 200 characters)')}>
            <input value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} />
          </Field>
          <button type="submit" className="secondary" disabled={busy}>
            <ShieldOff aria-hidden /> {t('Block')}
          </button>
        </form>
      </section>

      {data.state === 'loading' && <Skeleton rows={3} />}
      {data.state === 'error' && (
        <Notice kind="error">
          {t(data.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {data.state === 'ok' && data.data.bans.length === 0 && (
        <Empty title={t('Nobody is blocked')} icon={ShieldOff}>
          <p className="muted small">{t('People you block from sending files appear here.')}</p>
        </Empty>
      )}
      {data.state === 'ok' && data.data.bans.length > 0 && (
        <section className="card pad-0">
          <div className="up-bans-head">
            <h2>{t('Blocked people')}</h2>
            <span className="pill">{n(data.data.bans.length)}</span>
          </div>
          <ul className="up-bans">
            {data.data.bans.map((b) => (
              <li key={b.telegram_id}>
                <span className="row-ico danger" aria-hidden>
                  <ShieldOff />
                </span>
                <div className="up-ban-main">
                  <bdi dir="ltr" className="up-id up-ban-id">
                    {b.telegram_id}
                  </bdi>
                  <span className={b.reason ? '' : 'muted'}>{b.reason || t('No reason given')}</span>
                  <span className="muted small">{t('Blocked by admin {id}, {date}', { id: n(b.banned_by, { useGrouping: false }), date: dateTime(b.created_at, lang) })}</span>
                </div>
                <button type="button" className="ghost sm" onClick={() => setAsking(b)}>
                  <ShieldCheck aria-hidden /> {t('Unblock')}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      <Confirm
        open={!!asking}
        title={t('Unblock this person?')}
        body={t('They will be able to send files again.')}
        confirmLabel={t('Unblock')}
        onConfirm={() => asking && void remove(asking)}
        onClose={() => setAsking(null)}
      />
    </>
  )
}
