import { useEffect, useRef, useState } from 'react'
import { Folder, Search } from 'lucide-react'
import { hub, type UploaderCode, type UploaderFolder } from '../../api'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Notice } from '@kit/ui'

const MAX_SLUG = 37 // guard/v1 ticket: the slug has to fit the start parameter

export const fitsTicket = (slug: string) => /^[a-z0-9_-]{1,37}$/.test(slug) && slug.length <= MAX_SLUG

/** Picked codes: slug → title. */
export type Picked = Map<string, string>

/**
 * Picker lists the codes that really exist in one uploader, read from the
 * uploader's own API by the owner's browser: search, folder filter, and
 * multi-select (or single-select for "change destination").
 */
export function Picker({ instance, multi, picked, onChange }: { instance: string; multi: boolean; picked: Picked; onChange: (p: Picked) => void }) {
  const { t } = useT()
  const [q, setQ] = useState('')
  const [folder, setFolder] = useState('')
  const [folders, setFolders] = useState<UploaderFolder[]>([])
  const [items, setItems] = useState<UploaderCode[]>([])
  const [next, setNext] = useState('')
  const [total, setTotal] = useState(0)
  const [state, setState] = useState<'loading' | 'ok' | 'error'>('loading')
  const [err, setErr] = useState('')
  const seq = useRef(0)

  // folders, once (an uploader without folders answers an empty tree)
  useEffect(() => {
    hub.uploaderFolders(instance).then((r) => setFolders(r.folders), () => setFolders([]))
  }, [instance])

  // the list: server-side search, or the chosen folder's codes filtered here
  useEffect(() => {
    const my = ++seq.current
    setState('loading')
    const h = window.setTimeout(() => {
      const done = (list: UploaderCode[], nx: string, tot: number) => {
        if (my !== seq.current) return
        setItems(list)
        setNext(nx)
        setTotal(tot)
        setState('ok')
      }
      const fail = (e: unknown) => {
        if (my !== seq.current) return
        setErr(describe(e))
        setState('error')
      }
      if (folder) {
        hub.uploaderFolderCodes(instance, folder).then((list) => {
          const f = list.filter((c) => !q || c.slug.includes(q.toLowerCase()) || c.title.toLowerCase().includes(q.toLowerCase()))
          done(f, '', f.length)
        }, fail)
      } else {
        hub.uploaderCodes(instance, q.trim(), '').then((r) => done(r.items, r.next, r.total), fail)
      }
    }, 250)
    return () => window.clearTimeout(h)
  }, [instance, q, folder])

  async function more() {
    const my = seq.current
    try {
      const r = await hub.uploaderCodes(instance, q.trim(), next)
      if (my !== seq.current) return
      setItems((x) => [...x, ...r.items])
      setNext(r.next)
    } catch (e) {
      setErr(describe(e))
      setState('error')
    }
  }

  function toggle(c: UploaderCode) {
    const p = new Map(multi ? picked : [])
    if (multi && p.has(c.slug)) p.delete(c.slug)
    else p.set(c.slug, c.title)
    onChange(p)
  }
  const usable = items.filter((c) => fitsTicket(c.slug))
  const allOn = usable.length > 0 && usable.every((c) => picked.has(c.slug))
  function toggleAll() {
    const p = new Map(picked)
    for (const c of usable) {
      if (allOn) p.delete(c.slug)
      else p.set(c.slug, c.title)
    }
    onChange(p)
  }

  return (
    <div>
      <div className="row" style={{ marginBottom: 8, flexWrap: 'nowrap' }}>
        <div className="search" style={{ flex: 1 }}>
          <Search />
          <input type="search" value={q} placeholder={t('Search in the uploader’s codes')} onChange={(e) => setQ(e.target.value)} aria-label={t('Search')} />
        </div>
        {folders.length > 0 && (
          <label className="row" style={{ flex: 'none', gap: 6 }}>
            <Folder size={16} aria-hidden />
            <select value={folder} onChange={(e) => setFolder(e.target.value)} aria-label={t('Folder')} style={{ width: 'auto', maxWidth: 160 }}>
              <option value="">{t('All codes')}</option>
              {folders.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.title}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      {state === 'error' && <Notice kind="error">{t(err)}</Notice>}
      <div className="pick" role="listbox" aria-multiselectable={multi} aria-busy={state === 'loading'}>
        {state === 'loading' && items.length === 0 && <div className="skeleton-block"><div className="skeleton" /><div className="skeleton" style={{ width: '70%' }} /></div>}
        {state === 'ok' && items.length === 0 && <p className="muted" style={{ padding: 16, margin: 0 }}>{t('No code found in this uploader.')}</p>}
        {items.map((c) => {
          const fits = fitsTicket(c.slug)
          return (
            <label key={c.slug} className={fits ? '' : 'off'}>
              <input type={multi ? 'checkbox' : 'radio'} name="pick" disabled={!fits} checked={picked.has(c.slug)} onChange={() => toggle(c)} />
              <span className="grow">
                <div className="title">{c.title || c.slug}</div>
                <div className="meta">
                  <code>{c.slug}</code>
                  {!fits && <span className="pill warn">{t('Too long for a guardian link')}</span>}
                </div>
              </span>
            </label>
          )
        })}
      </div>
      <div className="row between" style={{ marginTop: 8 }}>
        <span className="muted small">{t('{n} of {total} shown', { n: n(items.length), total: n(total) })}</span>
        <div className="row">
          {multi && usable.length > 0 && (
            <button type="button" className="ghost" onClick={toggleAll}>
              {allOn ? t('Clear shown') : t('Select shown')}
            </button>
          )}
          {next && (
            <button type="button" className="ghost" onClick={more}>
              {t('Show more')}
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
