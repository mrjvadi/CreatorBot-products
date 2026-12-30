import { useEffect, useRef, useState } from 'react'
import { ImagePlus, Loader2, Trash2 } from 'lucide-react'
import { ApiError, api, type PageLook, type PageStyle, type PreviewStatus } from '../../api'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Chip, Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'

const LOOKS: { id: PageLook; name: string; swatch: [string, string, string] }[] = [
  { id: 'light', name: 'Light', swatch: ['#f4f6fb', '#ffffff', '#2563eb'] },
  { id: 'glass', name: 'Glass', swatch: ['#7f6bff', '#e9ecff', '#5b4bff'] },
  { id: 'night', name: 'Night', swatch: ['#0b1220', '#141d30', '#4f9cff'] },
  { id: 'custom', name: 'Own colors', swatch: ['#ffffff', '#f1f5f9', '#e11d48'] },
]
/** The accent each look has when none is chosen (as internal/subpage draws it). */
const ACCENT: Record<PageLook, string> = { light: '#2563eb', glass: '#5b4bff', night: '#4f9cff', custom: '#2563eb' }
const HEX = /^#[0-9a-fA-F]{6}$/
const same = (a: PageStyle, b: PageStyle) => (Object.keys(a) as (keyof PageStyle)[]).every((k) => a[k] === b[k])

/** A color field: the native picker plus the hex text, kept together. */
function ColorField({ label, value, onChange, fallback }: { label: string; value: string; onChange: (v: string) => void; fallback: string }) {
  const ok = value === '' || HEX.test(value)
  return (
    <Field label={label}>
      <span className="sp-color">
        <input type="color" aria-label={label} value={HEX.test(value) ? value : fallback} onChange={(e) => onChange(e.target.value)} />
        <input className="ltr" dir="ltr" value={value} placeholder={fallback} maxLength={7} aria-invalid={!ok} onChange={(e) => onChange(e.target.value.trim())} />
      </span>
    </Field>
  )
}

export function SubPageDesigner() {
  const { t } = useT()
  const toast = useToast()
  const [info, reload, set] = useLoad(() => api.subPage(), [])
  const [draft, setDraft] = useState<PageStyle | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [bad, setBad] = useState('')
  const file = useRef<HTMLInputElement>(null)
  const [logoV, setLogoV] = useState(0)
  useEffect(() => { if (info.state === 'ok') setDraft(info.data.style) }, [info])
  const saved = info.state === 'ok' ? info.data : null
  const dirty = !!saved && !!draft && !same(saved.style, draft)

  async function save() {
    if (!draft) return
    setBusy(true); setError(''); setBad('')
    try {
      set(await api.saveSubPage(draft))
      toast('ok', t('Saved'))
    } catch (e) {
      setError(describe(e))
      if (e instanceof ApiError) setBad(e.field)
    } finally { setBusy(false) }
  }
  async function logo(f: File | undefined) {
    if (!f) return
    setBusy(true); setError(''); setBad('')
    try { set(await api.uploadLogo(f)); setLogoV((v) => v + 1) } catch (e) { setError(describe(e)); setBad('logo') } finally { setBusy(false); if (file.current) file.current.value = '' }
  }
  async function dropLogo() {
    setBusy(true)
    try { set(await api.deleteLogo()); setLogoV((v) => v + 1) } catch (e) { setError(describe(e)) } finally { setBusy(false) }
  }
  const put = (k: keyof PageStyle, v: string) => setDraft((d) => (d ? { ...d, [k]: v } : d))

  return (
    <div className="page-stack has-sticky">
      <PageHead title={t('Subscription page')} sub={t('What customers see when they open their link: your name, logo and colors.')} />
      {info.state === 'loading' && <Skeleton rows={6} />}
      {info.state === 'error' && <Notice kind="error" retry={reload}>{t(info.error)}</Notice>}
      {saved && draft && (
        <>
          {!saved.enabled && <Notice kind="warn">{t('The public page is not switched on for this bot yet, so customers cannot open it. You can still design it here.')}</Notice>}
          <div className="sp-layout">
            <div className="page-stack">
              <section className="card">
                <div className="card-head"><div><h2>{t('Name and logo')}</h2></div></div>
                <Field label={t('Brand name')} hint={t('Shown at the top of the page. Empty shows «VPN».')}>
                  <input value={draft.brand} maxLength={40} onChange={(e) => put('brand', e.target.value)} aria-invalid={bad === 'brand'} />
                </Field>
                <div className="sp-logo">
                  <span className="sp-logo-box">{saved.has_logo ? <img src={`api/subpage/logo?v=${logoV}`} alt="" /> : <ImagePlus aria-hidden />}</span>
                  <div className="sp-logo-side">
                    <span className="field-label">{t('Logo')}</span>
                    <span className="hint">{t('PNG, JPG or WebP, up to 300 KB. It is resized and re-saved as PNG.')}</span>
                    <input ref={file} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={(e) => void logo(e.target.files?.[0])} aria-label={t('Logo')} />
                    <div className="row-actions">
                      <button type="button" className="secondary" disabled={busy} onClick={() => file.current?.click()}><ImagePlus /> {saved.has_logo ? t('Change logo') : t('Upload logo')}</button>
                      {saved.has_logo && <button type="button" className="ghost" disabled={busy} onClick={() => void dropLogo()}><Trash2 /> {t('Remove')}</button>}
                    </div>
                  </div>
                </div>
              </section>

              <section className="card">
                <div className="card-head"><div><h2>{t('Look')}</h2></div></div>
                <div className="sp-looks" role="radiogroup" aria-label={t('Look')}>
                  {LOOKS.map((l) => (
                    <button key={l.id} type="button" role="radio" aria-checked={draft.look === l.id} className="sp-look" onClick={() => put('look', l.id)}>
                      <span className="sp-sw" aria-hidden>{l.swatch.map((c) => <i key={c} style={{ background: c }} />)}</span>
                      <span>{t(l.name)}</span>
                    </button>
                  ))}
                </div>
                <div className="settings-grid">
                  <ColorField label={t('Accent color')} value={draft.accent} fallback={ACCENT[draft.look]} onChange={(v) => put('accent', v)} />
                  {draft.look === 'custom' && <ColorField label={t('Background')} value={draft.background} fallback="#f4f6fb" onChange={(v) => put('background', v)} />}
                  {draft.look === 'custom' && <ColorField label={t('Text color')} value={draft.foreground} fallback="#111827" onChange={(v) => put('foreground', v)} />}
                </div>
              </section>

              <section className="card">
                <div className="card-head"><div><h2>{t('Support')}</h2></div></div>
                <Field label={t('Support link')} hint={t('An https link, for example your Telegram support: https://t.me/name. Empty hides it.')}>
                  <input className="ltr" dir="ltr" inputMode="url" value={draft.support_url} placeholder="https://t.me/…" onChange={(e) => put('support_url', e.target.value.trim())} aria-invalid={bad === 'support_url'} />
                </Field>
              </section>
              <Notice kind="info">{t('The how-to-connect steps for {apps} are written for you and need no setup.', { apps: saved.apps.join('، ') })}</Notice>
            </div>

            <Preview draft={draft} logoV={logoV} hasLogo={saved.has_logo} />
          </div>
        </>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}
      {dirty && (
        <div className="savebar" role="region" aria-label={t('Unsaved changes')}>
          <span className="savebar-msg"><span className="dot" /> {t('Unsaved changes')}</span>
          <div className="savebar-actions">
            <button type="button" className="secondary" disabled={busy} onClick={() => saved && setDraft(saved.style)}>{t('Discard')}</button>
            <button type="button" disabled={busy} onClick={() => void save()}>{busy && <Loader2 className="spin" />} {t('Save')}</button>
          </div>
        </div>
      )}
    </div>
  )
}

/** The real page, drawn by the server from the draft, in a sandboxed frame. */
function Preview({ draft, logoV, hasLogo }: { draft: PageStyle; logoV: number; hasLogo: boolean }) {
  const { t, lang } = useT()
  const [pl, setPl] = useState<'fa' | 'en'>(lang === 'en' ? 'en' : 'fa')
  const [status, setStatus] = useState<PreviewStatus>('active')
  const [html, setHtml] = useState('')
  const [failed, setFailed] = useState(false)
  const valid = ['accent', 'background', 'foreground'].every((k) => { const v = draft[k as keyof PageStyle]; return v === '' || HEX.test(v) })
  const key = JSON.stringify([draft, pl, status, hasLogo, logoV])
  useEffect(() => {
    if (!valid) return
    let off = false
    const id = setTimeout(() => {
      api.previewSubPage({ ...draft, lang: pl, status }).then((h) => { if (!off) { setHtml(h); setFailed(false) } }).catch(() => { if (!off) setFailed(true) })
    }, 250)
    return () => { off = true; clearTimeout(id) }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, valid])
  return (
    <aside className="sp-preview card" aria-label={t('Live preview')}>
      <div className="card-head"><h2>{t('Live preview')}</h2></div>
      <div className="sp-controls">
        <span className="chips">
          <Chip pressed={pl === 'fa'} onClick={() => setPl('fa')}>فارسی</Chip>
          <Chip pressed={pl === 'en'} onClick={() => setPl('en')}>English</Chip>
        </span>
        <span className="chips">
          {(['active', 'expired', 'limited'] as const).map((s) => <Chip key={s} pressed={status === s} onClick={() => setStatus(s)}>{t({ active: 'Active', expired: 'Expired', limited: 'Out of data' }[s])}</Chip>)}
        </span>
      </div>
      {failed && <Notice kind="warn">{t('The preview could not be drawn.')}</Notice>}
      <div className="sp-frame">
        <iframe title={t('Live preview')} sandbox="" srcDoc={html} />
      </div>
    </aside>
  )
}
