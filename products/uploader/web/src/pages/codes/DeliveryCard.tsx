import { useEffect, useMemo, useState } from 'react'
import { ChevronLeft, Eye, FileText, Film, Image, Music, Send, ShieldCheck } from 'lucide-react'
import { deliveryApi, type CodeDelivery } from '../../api/delivery'
import { useT } from '@kit/i18n'
import { Confirm, Field, Notice, Skeleton, Switch, useToast } from '@kit/ui'
import { useSavable } from './savebar'
import { Link, describe, n, reasonText, rich, useLoad } from '@kit/lib'
import '../delivery/delivery.css'

// The "Delivery" card on a code: how its files reach a user. Every option
// here is also a bot command (/protect /cap /capabove /cover /preview).

export function DeliveryCard({ slug, canEdit }: { slug: string; canEdit: boolean }) {
  const { t } = useT()
  const [d, reload, setD] = useLoad(() => deliveryApi.code(slug), [slug])
  if (d.state === 'loading')
    return (
      <section className="card">
        <h2>
          <Send /> {t('Delivery')}
        </h2>
        <Skeleton rows={3} />
      </section>
    )
  if (d.state === 'error')
    return (
      <section className="card">
        <h2>
          <Send /> {t('Delivery')}
        </h2>
        <Notice kind="error">
          {t(d.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      </section>
    )
  return <Body slug={slug} d={d.data} canEdit={canEdit} onSaved={setD} />
}

function kindIcon(k: string) {
  switch (k) {
    case 'photo':
      return Image
    case 'video':
    case 'animation':
      return Film
    case 'audio':
    case 'voice':
      return Music
    default:
      return FileText
  }
}

function Body({ slug, d, canEdit, onSaved }: { slug: string; d: CodeDelivery; canEdit: boolean; onSaved: (d: CodeDelivery) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [protect, setProtect] = useState(d.protect)
  const [cap, setCap] = useState(d.cap)
  const [busy, setBusy] = useState(false)
  const [confirmPreview, setConfirmPreview] = useState(false)
  const [results, setResults] = useState<{ chat_id: number; ok: boolean; error?: string }[] | null>(null)

  useEffect(() => {
    setProtect(d.protect)
    setCap(d.cap)
  }, [d.protect, d.cap])

  const byPos = useMemo(() => new Map(d.items.map((i) => [i.position, i])), [d.items])

  // Forward lock and the total cap are fields: the page's save bar saves them.
  useSavable('delivery', {
    dirty: canEdit && (protect !== d.protect || cap !== d.cap),
    reset: () => {
      setProtect(d.protect)
      setCap(d.cap)
    },
    save: async () => {
      onSaved(await deliveryApi.saveCode(slug, { protect, cap }))
    },
  })

  async function preview() {
    setConfirmPreview(false)
    setBusy(true)
    try {
      setResults(await deliveryApi.sendPreview(slug))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  if (d.items.length === 0) {
    return (
      <section className="card">
        <h2>
          <Send /> {t('Delivery')}
        </h2>
        <p className="muted small">{t('This code has no files yet, so there is nothing to deliver.')}</p>
      </section>
    )
  }

  return (
    <>
      <section className="card">
        <h2>
          <ShieldCheck /> {t('Protection and limits')}
        </h2>
        <Switch checked={protect} onChange={setProtect} disabled={!canEdit} label={t('Forward lock')} hint={t('Users cannot forward or save the files (Telegram protect_content).')} />
        <div className="dlv-cap" style={{ marginTop: 14 }}>
          <Field label={t('Total delivery cap')} hint={t('0 means no cap. After this many deliveries in total the code stops, for everyone.')}>
            <input type="number" min={0} inputMode="numeric" value={cap} disabled={!canEdit} onChange={(e) => setCap(Math.max(0, parseInt(e.target.value, 10) || 0))} style={{ maxWidth: 180 }} />
          </Field>
          {d.cap > 0 ? (
            <>
              <div className="small" aria-live="polite">
                {t('{a} of {b} delivered', { a: n(d.delivered), b: n(d.cap) })}
                {d.delivered >= d.cap && (
                  <>
                    {' '}
                    <span className="pill off">{t('Full')}</span>
                  </>
                )}
              </div>
              <div className="bar-track" role="progressbar" aria-valuemin={0} aria-valuemax={d.cap} aria-valuenow={Math.min(d.delivered, d.cap)}>
                <div className={'bar-fill' + (d.delivered >= d.cap ? ' full' : '')} style={{ width: `${Math.min(100, (d.delivered / d.cap) * 100)}%` }} />
              </div>
            </>
          ) : (
            <div className="muted small">{t('{n} delivered so far', { n: n(d.delivered) })}</div>
          )}
        </div>
      </section>

      <section className="card">
        <h2>
          <Eye /> {t('How it will be sent')}
        </h2>
        <div className="dlv-plan" aria-label={t('How it will be sent')}>
          {d.plan.map((step, i) => {
            const first = byPos.get(step.positions[0] ?? -1)
            const K = kindIcon(first?.kind ?? '')
            return (
              <span key={i} style={{ display: 'contents' }}>
                {i > 0 && <ChevronLeft className="arrow flip-ltr" aria-hidden />}
                <span className={'pill' + (step.album ? ' ok' : '')}>
                  <K /> {step.album ? t('Album of {n}', { n: n(step.positions.length) }) : t(first?.kind ?? 'document')}
                </span>
              </span>
            )
          })}
        </div>
        {canEdit && (
          <div className="actions" style={{ justifyContent: 'flex-start', flexWrap: 'wrap', marginTop: 8 }}>
            <button type="button" className="secondary" onClick={() => setConfirmPreview(true)} disabled={busy || d.preview_chats === 0}>
              <Eye /> {t('Send a preview')}
            </button>
          </div>
        )}
        {canEdit && d.preview_chats === 0 && (
          <p className="muted small">{rich(t('No preview chat yet. Add one in {link}.'), { link: <Link to="/delivery">{t('Delivery settings')}</Link> })}</p>
        )}

        {results && (
          <ul className="dlv-results" aria-live="polite">
            {results.map((r) => (
              <li key={r.chat_id}>
                <span className={'pill ' + (r.ok ? 'ok' : 'off')}>{r.ok ? t('Sent') : t('Failed')}</span>
                <code>{r.chat_id}</code>
                {r.error && <span className="grow muted">{reasonText(r.error, t, 'Failed')}</span>}
              </li>
            ))}
          </ul>
        )}
      </section>

      <Confirm
        open={confirmPreview}
        title={t('Send a preview of {slug}', { slug })}
        body={t('The files are sent to {n} preview chat(s) now, without the signature.', { n: n(d.preview_chats) })}
        confirmLabel={t('Send')}
        onConfirm={preview}
        onClose={() => setConfirmPreview(false)}
      />
    </>
  )
}
