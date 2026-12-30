import { useState } from 'react'
import { Check, Plus } from 'lucide-react'
import { api, type GCode, type Target } from '../../api'
import { CopyButton, PageHead } from '@kit/ui'
import { useT } from '@kit/i18n'
import { Link, describe, n, navigate, useLoad } from '@kit/lib'
import { Empty, Field, Notice, Skeleton } from '@kit/ui'
import { Picker, type Picked } from './Picker'

export function NewCodePage() {
  const { t } = useT()
  const [targets, reload] = useLoad(() => api.targets(), [])
  const [tid, setTid] = useState(0)
  const [picked, setPicked] = useState<Picked>(new Map())
  const [param, setParam] = useState('')
  const [title, setTitle] = useState('')
  const [custom, setCustom] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [made, setMade] = useState<GCode[] | null>(null)

  if (targets.state === 'loading') return <Skeleton rows={4} />
  if (targets.state === 'error') return <Notice kind="error" retry={reload}>{t(targets.error)}</Notice>
  const usable = targets.data.filter((x) => x.enabled && x.connected)
  const tgt: Target | undefined = usable.find((x) => x.id === tid)

  if (made) return <Result made={made} />

  if (usable.length === 0)
    return (
      <>
        <PageHead title={t('New link')} />
        <Empty title={t('No bot is ready yet.')}>
          <p className="muted small">{t('Connect one of your uploaders first.')}</p>
          <Link to="/bots" className="btn">
            {t('Connect a bot')}
          </Link>
        </Empty>
      </>
    )

  const count = tgt?.kind === 'uploader' ? picked.size : tgt ? 1 : 0
  async function create() {
    if (!tgt) return
    setBusy(true)
    setErr('')
    try {
      const items = tgt.kind === 'uploader' ? [...picked].map(([slug, ttl]) => ({ slug, title: ttl })) : [{ slug: param.trim(), title: title.trim() }]
      const r = await api.addCodes(tgt.id, items, count === 1 && custom.trim() ? custom.trim() : undefined)
      setMade(r.items)
    } catch (e) {
      setErr(describe(e))
      setBusy(false)
    }
  }

  const step = tgt ? 2 : 1
  return (
    <>
      <PageHead title={t('New link')} sub={t('Choose the bot, then the code. You get a link for your channel.')} back={{ to: '/codes', label: t('Back') }} />
      <section className="card has-sticky">
        <ol className="stepper" aria-label={t('Steps')} style={{ listStyle: 'none', padding: 0, margin: '0 0 16px' }}>
          <li style={{ display: 'contents' }}>
            <button type="button" className={'st' + (step > 1 ? ' done' : '')} aria-current={step === 1 ? 'step' : undefined} onClick={() => { setTid(0); setPicked(new Map()) }}>
              <span className="num">{step > 1 ? <Check /> : n(1)}</span> {t('Choose the bot')}
            </button>
          </li>
          <li className="bar" aria-hidden />
          <li style={{ display: 'contents' }}>
            <span className="st" aria-current={step === 2 ? 'step' : undefined}>
              <span className="num">{n(2)}</span> {tgt?.kind === 'external' ? t('Where to?') : t('Choose the codes')}
            </span>
          </li>
        </ol>
        {!tgt && (
          <div className="pick" role="radiogroup" aria-label={t('Bot')}>
            {usable.map((x) => (
              <label key={x.id}>
                <input type="radio" name="bot" checked={tid === x.id} onChange={() => { setTid(x.id); setPicked(new Map()) }} />
                <span className="grow">
                  <div className="title">{x.label}</div>
                  <div className="meta"><bdi>@{x.bot_username}</bdi></div>
                </span>
                {x.kind === 'external' && <span className="pill warn">{t('Not protected')}</span>}
              </label>
            ))}
          </div>
        )}
        {tgt && (
          <>
            <div className="chosen">
              <div className="grow">
                {tgt.label}
                <small><bdi>@{tgt.bot_username}</bdi></small>
              </div>
              {usable.length > 1 && (
                <button type="button" className="ghost sm" onClick={() => { setTid(0); setPicked(new Map()) }}>
                  {t('Change bot')}
                </button>
              )}
            </div>
            {tgt.kind === 'uploader' && tgt.uploader_instance ? (
              <>
                <p className="lead">{t('These are the real codes of that uploader. Pick one or many.')}</p>
                <Picker instance={tgt.uploader_instance} multi picked={picked} onChange={setPicked} />
              </>
            ) : (
              <>
                <Notice kind="warn">{t('This bot cannot tell who came through the guardian. People can also open it directly.')}</Notice>
                <Field label={t('Start parameter')} hint={t('What comes after ?start= in the other bot’s link. Can be empty.')}>
                  <input className="ltr" value={param} maxLength={64} onChange={(e) => setParam(e.target.value)} />
                </Field>
                <Field label={t('Title')} hint={t('Only for you, to recognise the link.')}>
                  <input value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} />
                </Field>
              </>
            )}
            {count === 1 && (
              <Field label={t('Your own code (optional)')} hint={t('4 to 32 letters, digits, - or _. Empty: one is made for you.')}>
                <input className="ltr" value={custom} maxLength={32} onChange={(e) => setCustom(e.target.value.toLowerCase())} placeholder="summer-1" />
              </Field>
            )}
            {err && <Notice kind="error">{t(err)}</Notice>}
            <div className="actions sticky">
              <button type="button" disabled={busy || count === 0} onClick={create}>
                <Plus /> {count > 1 ? t('Make {n} links', { n: n(count) }) : t('Make the link')}
              </button>
            </div>
          </>
        )}
      </section>
    </>
  )
}

function Result({ made }: { made: GCode[] }) {
  const { t } = useT()
  const all = made.map((c) => `${c.title || c.slug}\n${c.link}`).join('\n\n')
  return (
    <>
      <PageHead title={t('Your links')} sub={t('Put these in your channel. Each one opens the guardian first.')}>
        <button type="button" onClick={() => navigate('/codes')}>
          <Check /> {t('Done')}
        </button>
      </PageHead>
      {made.some((c) => c.created === false) && <Notice kind="ok">{t('Some codes already had a link; the same link is shown.')}</Notice>}
      <div className="card pad-0">
        {made.map((c) => (
          <div key={c.id} className="link-out">
            <div className="grow">
              <div className="title" style={{ fontWeight: 500 }}>{c.title || c.slug || c.code}</div>
              <code className="ltr">{c.link.replace('https://', '')}</code>
            </div>
            <CopyButton text={c.link} label={t('Copy')} />
          </div>
        ))}
      </div>
      {made.length > 1 && (
        <div className="actions" style={{ justifyContent: 'flex-start' }}>
          <CopyButton text={all} label={t('Copy all')} />
        </div>
      )}
    </>
  )
}
