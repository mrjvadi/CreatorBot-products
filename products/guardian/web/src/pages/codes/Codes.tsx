import { useEffect, useState } from 'react'
import { AlertTriangle, ExternalLink, Pencil, Plus, Search, Trash2 } from 'lucide-react'
import { api, type GCode, type Target } from '../../api'
import { useMe } from '../../App'
import { CopyButton, PageHead } from '@kit/ui'
import { useT } from '@kit/i18n'
import { Link, describe, n, navigate, useLoad } from '@kit/lib'
import { Chip, Confirm, Empty, Field, Notice, Skeleton, useToast } from '@kit/ui'
import { Picker, type Picked } from './Picker'
import { useUploaderSlugs } from './slugs'

export function CodesPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [q, setQ] = useState('')
  const [target, setTarget] = useState(0)
  const [offset, setOffset] = useState(0)
  const [targets] = useLoad(() => api.targets(), [])
  const [page, reload] = useLoad(() => api.codes({ q, target, offset, limit: 30 }), [q, target, offset])
  const [editing, setEditing] = useState<GCode | null>(null)
  const [removing, setRemoving] = useState<GCode | null>(null)
  const tg = targets.state === 'ok' ? targets.data : []
  const slugs = useUploaderSlugs(tg)
  useEffect(() => setOffset(0), [q, target])
  const byId = new Map(tg.map((x) => [x.id, x]))
  const can = me.perms.targets
  if (editing) return <EditPage code={editing} targets={tg} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); reload(); toast('ok', t('Saved')) }} />

  return (
    <>
      <PageHead title={t('Links')} sub={t('Each link in your channel opens the guardian first, then the file bot.')}>
        {can && (
          <button type="button" onClick={() => navigate('/codes/new')}>
            <Plus /> {t('New link')}
          </button>
        )}
      </PageHead>
      <div className="card">
        <div className="toolbar g-toolbar">
          <div className="search">
            <Search />
            <input type="search" value={q} placeholder={t('Search by title or code')} onChange={(e) => setQ(e.target.value)} aria-label={t('Search')} />
          </div>
          {tg.length > 1 && (
            <div className="chips" role="group" aria-label={t('Bot')}>
              <Chip pressed={target === 0} onClick={() => setTarget(0)} count={n(tg.reduce((a, x) => a + x.codes, 0))}>
                {t('All bots')}
              </Chip>
              {tg.map((x) => (
                <Chip key={x.id} pressed={target === x.id} onClick={() => setTarget(x.id)} count={n(x.codes)}>
                  {x.label}
                </Chip>
              ))}
            </div>
          )}
          {page.state === 'ok' && <span className="total">{t('{n} links', { n: n(page.data.total) })}</span>}
        </div>
      </div>
      {page.state === 'loading' && <Skeleton rows={4} />}
      {page.state === 'error' && <Notice kind="error" retry={reload}>{t(page.error)}</Notice>}
      {page.state === 'ok' && page.data.items.length === 0 && (
        <Empty title={q || target ? t('Nothing found') : t('No links yet')}>
          {!q && !target && (
            <>
              <p className="muted small">{t('Pick a code from your uploader and get a link for your channel.')}</p>
              {can && (
                <button type="button" onClick={() => navigate('/codes/new')}>
                  <Plus /> {t('New link')}
                </button>
              )}
            </>
          )}
        </Empty>
      )}
      {page.state === 'ok' && page.data.items.length > 0 && (
        <>
          <div className="gd-grid">
            {page.data.items.map((c) => {
              const tgt = byId.get(c.target_id)
              const known = slugs.get(c.target_id)
              const missing = tgt?.kind === 'uploader' && known instanceof Set && !known.has(c.slug)
              return (
                <section key={c.id} className="card gd-code">
                  <div className="gd-title">{c.title || c.slug || c.code}</div>
                  <code title={t('The guardian code in the link')}>{c.code}</code>
                  <dl className="gd-facts">
                    {tgt && <div><dt>{t('Bot')}</dt><dd>{tgt.label}</dd></div>}
                    <div><dt>{t('Entered')}</dt><dd>{n(c.entered)}</dd></div>
                    <div><dt>{t('Sent on')}</dt><dd>{n(c.sent)}</dd></div>
                  </dl>
                  {(missing || (tgt && !tgt.enabled)) && (
                    <div className="gd-pills">
                      {missing && (
                        <span className="pill warn" title={t('This code no longer exists in the uploader. People who open the link will not get a file.')}>
                          <AlertTriangle /> {t('Missing in the uploader')}
                        </span>
                      )}
                      {tgt && !tgt.enabled && <span className="pill off">{t('Off')}</span>}
                    </div>
                  )}
                  <div className="btn-row gd-push">
                    <CopyButton text={c.link} label={t('Copy link')} className="secondary sm" />
                    <button type="button" className="ghost icon" title={t('Open link')} aria-label={t('Open link')} onClick={() => window.open(c.link, '_blank', 'noopener,noreferrer')}>
                      <ExternalLink />
                    </button>
                    {can && (
                      <>
                        <button type="button" className="ghost icon" title={t('Change')} aria-label={t('Change')} onClick={() => setEditing(c)}>
                          <Pencil />
                        </button>
                        <button type="button" className="danger icon" title={t('Delete')} aria-label={t('Delete')} onClick={() => setRemoving(c)}>
                          <Trash2 />
                        </button>
                      </>
                    )}
                  </div>
                </section>
              )
            })}
          </div>
          <div className="card g-pager">
            <span className="muted small">{t('{n} of {total} shown', { n: n(Math.min(offset + 30, page.data.total)), total: n(page.data.total) })}</span>
            <div className="row">
              <button type="button" className="secondary" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 30))}>
                {t('Previous')}
              </button>
              <button type="button" className="secondary" disabled={offset + 30 >= page.data.total} onClick={() => setOffset(offset + 30)}>
                {t('Next')}
              </button>
            </div>
          </div>
        </>
      )}
      {tg.length === 0 && targets.state === 'ok' && (
        <Notice kind="warn">
          {t('No bot is connected yet.')} <Link to="/bots">{t('Connect a bot')}</Link>
        </Notice>
      )}

      <Confirm
        open={removing !== null}
        title={t('Delete this link?')}
        body={t('The link already placed in channels stops working. The code in the uploader is not touched.')}
        confirmLabel={t('Delete')}
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          const c = removing
          setRemoving(null)
          if (c) api.deleteCode(c.id).then(() => { toast('ok', t('Deleted')); reload() }, (e) => toast('error', t(describe(e))))
        }}
      />
    </>
  )
}

// EditPage changes where a link leads (K3): the guardian code, and so the
// link in the channel, stays the same. A full page, not a popup.
function EditPage({ code, targets, onClose, onSaved }: { code: GCode; targets: Target[]; onClose: () => void; onSaved: () => void }) {
  const { t } = useT()
  const [tid, setTid] = useState(code.target_id)
  const tgt = targets.find((x) => x.id === tid)
  const [picked, setPicked] = useState<Picked>(new Map(code.slug ? [[code.slug, code.title]] : []))
  const [param, setParam] = useState(code.slug)
  const [title, setTitle] = useState(code.title)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const usable = targets.filter((x) => x.enabled && x.connected)
  const slug = tgt?.kind === 'uploader' ? ([...picked.keys()][0] ?? '') : param.trim()
  const ok = !!tgt && (tgt.kind === 'external' || slug !== '')

  async function save() {
    setBusy(true)
    setErr('')
    try {
      const nextTitle = tgt?.kind === 'uploader' ? ([...picked.values()][0] ?? title) : title
      await api.patchCode(code.id, { target_id: tid, slug, title: nextTitle })
      onSaved()
    } catch (e) {
      setErr(describe(e))
      setBusy(false)
    }
  }
  return (
    <div className="page-stack">
      <PageHead title={t('Change where this link leads')} sub={<>{t('The link stays the same:')} <code>{code.link.replace('https://', '')}</code></>} />
      <section className="card gd-detail">
      <Field label={t('Bot')}>
        <select value={tid} onChange={(e) => { setTid(Number(e.target.value)); setPicked(new Map()) }}>
          {(usable.some((x) => x.id === code.target_id) ? usable : [...usable, ...targets.filter((x) => x.id === code.target_id)]).map((x) => (
            <option key={x.id} value={x.id}>
              {x.label}
            </option>
          ))}
        </select>
      </Field>
      {tgt?.kind === 'uploader' && tgt.uploader_instance ? (
        <Picker instance={tgt.uploader_instance} multi={false} picked={picked} onChange={setPicked} />
      ) : (
        <>
          <Field label={t('Start parameter')} hint={t('What comes after ?start= in the other bot’s link. Can be empty.')}>
            <input className="ltr" value={param} maxLength={64} onChange={(e) => setParam(e.target.value)} />
          </Field>
          <Field label={t('Title')}>
            <input value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} />
          </Field>
        </>
      )}
      {err && <Notice kind="error">{t(err)}</Notice>}
      <div className="actions">
        <button type="button" className="secondary" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button type="button" disabled={!ok || busy} onClick={save}>
          {t('Save')}
        </button>
      </div>
      </section>
    </div>
  )
}
