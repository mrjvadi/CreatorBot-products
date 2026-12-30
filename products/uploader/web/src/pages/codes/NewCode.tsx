import { useEffect, useState } from 'react'
import { Plus } from 'lucide-react'
import { codesApi } from '../../api/codes'
import { useT } from '@kit/i18n'
import { Link, describe, navigate, rich } from '@kit/lib'
import { Field, Notice, PageHead, Switch, useToast } from '@kit/ui'
import './codes.css'

const SLUG = /^[A-Za-z0-9_-]{0,64}$/
const PREFIX = /^[a-z0-9_-]{0,20}$/

// NewCodePage creates a code. The code itself is optional: left empty it is a
// random one with the instance's prefix, as the bot's /newcode does.
export function NewCodePage({ folder = '' }: { folder?: string }) {
  const { t } = useT()
  const toast = useToast()
  const [slug, setSlug] = useState('')
  const [title, setTitle] = useState('')
  const [attach, setAttach] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const [prefix, setPrefix] = useState('')
  const [savedPrefix, setSavedPrefix] = useState('')
  const [prefixBusy, setPrefixBusy] = useState(false)
  useEffect(() => {
    let live = true
    codesApi.prefix().then(
      (p) => {
        if (!live) return
        setPrefix(p.prefix)
        setSavedPrefix(p.prefix)
      },
      () => {},
    )
    return () => {
      live = false
    }
  }, [])

  const slugBad = !SLUG.test(slug.trim())
  const prefixBad = !PREFIX.test(prefix)

  async function savePrefix() {
    setPrefixBusy(true)
    try {
      const r = await codesApi.setPrefix(prefix)
      setPrefix(r.prefix)
      setSavedPrefix(r.prefix)
      toast('ok', t('Prefix saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setPrefixBusy(false)
    }
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (slugBad) return
    setBusy(true)
    setError('')
    try {
      const c = await codesApi.create({ slug: slug.trim(), title: title.trim(), attach, folder_id: folder || undefined })
      toast('ok', t('Code {slug} created', { slug: c.slug }))
      navigate(`/codes/${encodeURIComponent(c.slug)}`)
    } catch (e) {
      setError(describe(e))
      setBusy(false)
    }
  }

  const back = folder ? `/media/${encodeURIComponent(folder)}` : '/codes'
  return (
    <div className="page-stack new-code">
      <PageHead title={t('New code')} sub={t('Create a code, then add its files by sending them to the bot.')} back={{ to: back, label: t('Codes') }} />

      <section className="card new-code-card">
        <form onSubmit={submit}>
          {error && <Notice kind="error">{t(error)}</Notice>}
          <Field label={t('Code')} hint={slugBad ? t('Letters, digits, - and _ only, up to 64. Case does not matter.') : t('Leave empty for a random code')}>
            <input className="ltr" value={slug} onChange={(e) => setSlug(e.target.value)} placeholder={prefix + 'k3m9x2ab'} autoCapitalize="off" autoCorrect="off" spellCheck={false} aria-invalid={slugBad} />
          </Field>
          <Field label={t('Title')} hint={t('Only you see the title. Empty means the code itself.')}>
            <input value={title} maxLength={200} onChange={(e) => setTitle(e.target.value)} />
          </Field>
          <div className="rows">
            <Switch checked={attach} onChange={setAttach} label={t('Send the files to the bot right after')} hint={t('The bot will message you and wait for the files.')} />
          </div>
          <div className="btn-row new-code-actions">
            <Link to={back} className="btn secondary">
              {t('Cancel')}
            </Link>
            <button type="submit" disabled={busy || slugBad}>
              <Plus /> {busy ? t('Creating…') : t('Create code')}
            </button>
          </div>
        </form>
        <details className="new-code-prefix">
          <summary>{t('Prefix for random codes')}</summary>
          <p className="lead">{rich(t('For example ux_ gives {example}. Empty means no prefix.'), { example: <code>ux_k3m9x2ab</code> })}</p>
          <div className="prefix-row">
            <input className="ltr" aria-label={t('Prefix for random codes')} value={prefix} maxLength={20} onChange={(e) => setPrefix(e.target.value.toLowerCase())} placeholder="ux_" aria-invalid={prefixBad} autoCapitalize="off" spellCheck={false} />
            <button type="button" className="secondary" onClick={savePrefix} disabled={prefixBusy || prefixBad || prefix === savedPrefix}>
              {t('Save prefix')}
            </button>
          </div>
        </details>
      </section>
    </div>
  )
}
