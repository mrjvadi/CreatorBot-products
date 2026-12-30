import { useCallback, useEffect, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, ChevronDown, FileText, Image, ImagePlus, Link2, Music, Pencil, Plus, SlidersHorizontal, Trash2, Upload, Video, X } from 'lucide-react'
import { ApiError, api, type Code } from '../../api'
import { codesApi } from '../../api/codes'
import { deliveryApi, type CodeDelivery, type DeliveryItem } from '../../api/delivery'
import { EmojiText } from '@kit/emoji'
import { useT } from '@kit/i18n'
import { describe, n, rich } from '@kit/lib'
import { Confirm, InstantTag, Notice, Switch, useToast } from '@kit/ui'
import './codes.css'

/** Telegram's caption limit. */
const MAX_CAPTION = 1024
const POLL_MS = 2000

type Props = {
  code: Code
  canEdit: boolean
  botUsername: string
  onChanged: (c: Code) => void
}

// ItemsCard is the Files card of the code editor: the list with reorder,
// caption editing and removal, and the "send the files to the bot" flow with
// its live status. Every change here is applied at once through its own
// request (not with the form's Save), and each answer replaces the code.
export function ItemsCard({ code, canEdit, botUsername, onChanged }: Props) {
  const { t } = useT()
  const toast = useToast()
  const items = code.item_list ?? []
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState<number | null>(null)
  const [removing, setRemoving] = useState<number | null>(null)
  const [open, setOpen] = useState<number | null>(null)
  const [waiting, setWaiting] = useState<number | 'all' | null>(null)
  // Per-file delivery options (caption position, cover) belong to the file, so
  // they live in this list. No right to read them: the list just has no options.
  const [dl, setDl] = useState<CodeDelivery | null>(null)
  const sig = JSON.stringify(items.map((i) => [i.position, i.kind, i.caption]))
  useEffect(() => {
    let live = true
    deliveryApi.code(code.slug).then(
      (d) => live && setDl(d),
      () => live && setDl(null),
    )
    return () => {
      live = false
    }
  }, [code.slug, sig])
  const opts = new Map<number, DeliveryItem>(dl ? dl.items.map((i) => [i.position, i]) : [])
  const viaBot = !!dl?.cover_via_bot
  const hasVideo = !!dl?.items.some((i) => i.can_cover)

  // While the bot waits for a cover photo, look for it every few seconds.
  useEffect(() => {
    if (waiting === null) return
    const before = JSON.stringify(dl ? dl.items.map((i) => i.cover) : [])
    const id = window.setInterval(async () => {
      try {
        const d = await deliveryApi.code(code.slug)
        setDl(d)
        if (JSON.stringify(d.items.map((i) => i.cover)) !== before) {
          setWaiting(null)
          toast('ok', t('Cover saved'))
        }
      } catch {
        /* the next poll shows the truth */
      }
    }, POLL_MS)
    return () => window.clearInterval(id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting, code.slug])

  async function saveOpt(position: number, patch: { caption_above?: boolean; clear_cover?: boolean }, okText: string) {
    setBusy(true)
    try {
      setDl(await deliveryApi.saveCode(code.slug, { items: [{ position, ...patch }] }))
      toast('ok', okText)
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  async function askCover(position: number | null) {
    setBusy(true)
    try {
      await deliveryApi.requestCover(code.slug, position)
      setWaiting(position === null ? 'all' : position)
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function run(op: () => Promise<Code>, okText?: string) {
    setBusy(true)
    try {
      onChanged(await op())
      if (okText) toast('ok', okText)
      return true
    } catch (e) {
      toast('error', t(describe(e)))
      // A stale view (the bot added or someone removed a file meanwhile) is
      // refused with 400/404: show what is really there before they retry.
      if (e instanceof ApiError && (e.status === 400 || e.status === 404)) {
        try {
          onChanged(await api.code(code.slug))
          toast('error', t('The files changed meanwhile; the list was refreshed. Try again.'))
        } catch {
          /* the first error already told them */
        }
      }
      return false
    } finally {
      setBusy(false)
    }
  }

  const move = (i: number, to: number) => {
    const order = items.map((it) => it.position)
    const [x] = order.splice(i, 1)
    order.splice(to, 0, x!)
    return run(() => codesApi.reorder(code.slug, order), t('Order saved'))
  }

  return (
    <section className="card span-12">
      <div className="files-head">
        <h2>
          <FileText /> {t('Files')} ({n(code.items)}) <InstantTag />
        </h2>
        {canEdit && hasVideo && viaBot && (
          <button type="button" className="secondary" disabled={busy || waiting !== null} onClick={() => askCover(null)}>
            <Upload /> {t('One cover for every video')}
          </button>
        )}
      </div>
      {canEdit && <p className="muted small">{t('Everything on this page applies at once; you do not need to press Save.')}</p>}
      {waiting !== null && (
        <Notice kind="ok">
          {rich(t('Now send the cover photo to the bot. It is applied when the bot receives it; send {cmd} to cancel.'), { cmd: <code>/cancel</code> })}{' '}
          <button type="button" className="ghost" onClick={() => setWaiting(null)}>
            {t('Stop waiting')}
          </button>
        </Notice>
      )}
      {canEdit && <AttachBox code={code} botUsername={botUsername} onChanged={onChanged} />}
      {canEdit && <AddLinkBox slug={code.slug} onChanged={onChanged} />}

      {items.length === 0 ? (
        <p className="muted small">{canEdit ? t('No files yet. Add them with the button above.') : t('No files yet.')}</p>
      ) : (
        <ul className="file-list">
          {items.map((it, i) => {
            const K = kindIcon(it.kind)
            const isEditing = editing === it.position
            const o = opts.get(it.position)
            const hasOpts = !!o && (o.can_caption_above || o.can_cover)
            const expanded = open === it.position
            return (
              <li key={it.position} className={'file-row' + (it.stale ? ' stale' : '')}>
                <span className="idx num" aria-label={t('File {n} of {total}', { n: n(i + 1), total: n(items.length) })}>
                  {n(i + 1)}
                </span>
                <span className="pill">
                  <K /> {t(it.kind)}
                </span>
                {isEditing ? (
                  <CaptionEditor
                    initial={it.caption}
                    busy={busy}
                    onCancel={() => setEditing(null)}
                    onSave={async (text) => {
                      if (await run(() => codesApi.setCaption(code.slug, it.position, text), t('Caption saved'))) setEditing(null)
                    }}
                  />
                ) : (
                  <span className="cap">
                    {it.kind === 'link' && it.url && (
                      <a className="link-url" href={it.url} target="_blank" rel="noreferrer noopener" dir="ltr">
                        {it.button_text} · {it.url}
                      </a>
                    )}
                    {it.caption ? <EmojiText text={it.caption} spans={it.emoji} /> : <span className="muted">{t('no caption')}</span>} {it.stale && <span className="pill off">{t('old')}</span>}
                    {o && (o.cover || o.caption_above) && (
                      <span className="file-tags">
                        {o.cover && (
                          <span className="pill ok">
                            <Image /> {t('Cover set')}
                          </span>
                        )}
                        {o.caption_above && <span className="pill">{t('Caption above')}</span>}
                      </span>
                    )}
                  </span>
                )}
                {canEdit && !isEditing && (
                  <span className="tools">
                    {hasOpts && (
                      <button type="button" className={'ghost' + (expanded ? ' on' : '')} aria-expanded={expanded} onClick={() => setOpen(expanded ? null : it.position)} aria-label={t('Delivery options of this file')} title={t('Delivery options of this file')}>
                        <SlidersHorizontal />
                        <ChevronDown className="chev" />
                      </button>
                    )}
                    <button type="button" className="ghost" disabled={busy || i === 0} onClick={() => move(i, i - 1)} aria-label={t('Move up')} title={t('Move up')}>
                      <ArrowUp />
                    </button>
                    <button type="button" className="ghost" disabled={busy || i === items.length - 1} onClick={() => move(i, i + 1)} aria-label={t('Move down')} title={t('Move down')}>
                      <ArrowDown />
                    </button>
                    <button type="button" className="ghost" disabled={busy} onClick={() => setEditing(it.position)} aria-label={t('Edit caption')} title={t('Edit caption')}>
                      <Pencil />
                    </button>
                    <button type="button" className="danger" disabled={busy} onClick={() => setRemoving(it.position)} aria-label={t('Remove file')} title={t('Remove file')}>
                      <Trash2 />
                    </button>
                  </span>
                )}
                {expanded && o && (
                  <div className="opts">
                    <div className="opts-title">{t('Delivery options of this file')}</div>
                    {o.can_caption_above && (
                      <Switch
                        checked={o.caption_above}
                        disabled={!canEdit || busy}
                        onChange={(v) => void saveOpt(it.position, { caption_above: v }, t('Saved'))}
                        label={t('Caption above the media')}
                        hint={t('The caption is shown over the photo or video instead of under it.')}
                      />
                    )}
                    {o.can_cover && (
                      <div className="opt-cover">
                        <div className="grow">
                          <strong>{t('Video cover')}</strong>
                          <span className="hint">{o.cover ? t('A cover photo is set for this video.') : t('No cover: Telegram shows the first frame.')}</span>
                        </div>
                        {canEdit && viaBot && (
                          <button type="button" className="secondary" disabled={busy || waiting !== null} onClick={() => askCover(it.position)}>
                            <ImagePlus /> {o.cover ? t('Change cover') : t('Set cover')}
                          </button>
                        )}
                        {canEdit && o.cover && (
                          <button type="button" className="danger" disabled={busy} onClick={() => void saveOpt(it.position, { clear_cover: true }, t('Cover removed'))}>
                            <Trash2 /> {t('Remove cover')}
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}

      <Confirm
        open={removing !== null}
        title={t('Remove file {n}?', { n: n(Math.max(0, items.findIndex((it) => it.position === removing)) + 1) })}
        body={t('The file is removed from this code. The files after it move up. This cannot be undone.')}
        confirmLabel={t('Remove')}
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          const pos = removing
          setRemoving(null)
          if (pos !== null) void run(() => codesApi.removeItem(code.slug, pos), t('File removed'))
        }}
      />
    </section>
  )
}

function CaptionEditor({ initial, busy, onSave, onCancel }: { initial: string; busy: boolean; onSave: (text: string) => void; onCancel: () => void }) {
  const { t } = useT()
  const [text, setText] = useState(initial)
  const ref = useRef<HTMLTextAreaElement>(null)
  useEffect(() => ref.current?.focus(), [])
  const len = [...text].length
  return (
    <div className="edit">
      <label className="field" style={{ margin: 0 }}>
        <span className="field-label">{t('Caption')}</span>
        <textarea ref={ref} value={text} maxLength={MAX_CAPTION} onChange={(e) => setText(e.target.value)} />
        <span className="hint">{t('Editing the caption removes its bold, links and other formatting.')}</span>
      </label>
      <div className="foot">
        <span className="muted small num">
          {n(len)} / {n(MAX_CAPTION)}
        </span>
        <span className="row">
          <button type="button" className="secondary" onClick={onCancel} disabled={busy}>
            <X /> {t('Cancel')}
          </button>
          <button type="button" onClick={() => onSave(text)} disabled={busy || text === initial}>
            {t('Save caption')}
          </button>
        </span>
      </div>
    </div>
  )
}

// AttachBox is "send the files to the bot": the panel cannot receive Telegram
// files, so it asks the bot to wait for them from this admin and shows them
// arriving. Status is polled only while waiting.
function AttachBox({ code, botUsername, onChanged }: { code: Code; botUsername: string; onChanged: (c: Code) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [state, setState] = useState<'idle' | 'starting' | 'waiting' | 'unavailable'>('idle')
  const [notified, setNotified] = useState(true)
  const known = useRef(code.items)
  const added = useRef(0)
  const slug = code.slug
  known.current = code.items

  // Resume: the admin may have started attaching (here or with /attach) before
  // this page loaded.
  useEffect(() => {
    let live = true
    codesApi.attachStatus(slug).then(
      (s) => live && (s.available ? s.waiting && setState('waiting') : setState('unavailable')),
      () => {},
    )
    return () => {
      live = false
    }
  }, [slug])

  const poll = useCallback(async () => {
    try {
      const s = await codesApi.attachStatus(slug)
      if (s.items !== known.current) {
        added.current += Math.max(0, s.items - known.current)
        onChanged(await api.code(slug))
      }
      if (!s.waiting) {
        setState('idle')
        toast('ok', added.current > 0 ? t('{n} file(s) were added', { n: n(added.current) }) : t('The bot has stopped waiting'))
        added.current = 0
      }
    } catch {
      /* one missed poll is nothing; the next one shows the truth */
    }
  }, [slug, onChanged, toast, t])

  useEffect(() => {
    if (state !== 'waiting') return
    const id = window.setInterval(poll, POLL_MS)
    return () => window.clearInterval(id)
  }, [state, poll])

  async function start() {
    setState('starting')
    added.current = 0
    try {
      const r = await codesApi.attachRequest(slug)
      setNotified(r.notified)
      setState(r.waiting ? 'waiting' : 'idle')
    } catch (e) {
      setState('idle')
      toast('error', t(describe(e)))
    }
  }

  async function stop() {
    try {
      await codesApi.attachCancel(slug)
    } catch (e) {
      toast('error', t(describe(e)))
      return
    }
    await poll()
    setState('idle')
  }

  const bot = botUsername ? ` (@${botUsername.replace(/^@/, '')})` : ''
  if (state === 'unavailable')
    return <Notice kind="warn">{rich(t('Adding files from the panel is not available here. Use /attach {slug} in the bot.'), { slug: <code>{slug}</code> })}</Notice>

  if (state === 'waiting')
    return (
      <>
        <div className="attach-box waiting" role="status">
          <div className="text">
            <strong>
              <span className="pulse" aria-hidden /> {t('Waiting for your files')}
            </strong>
            <span className="small" aria-live="polite">
              {t('Send the files to the bot{bot} now. Albums count as one reply. {n} added so far.', { bot, n: n(added.current) })}
            </span>
          </div>
          <button type="button" className="secondary" onClick={stop}>
            {t('Finish adding')}
          </button>
        </div>
        {!notified && <Notice kind="warn">{t('Open the bot in Telegram and press Start, then send the files; it could not message you first.')}</Notice>}
      </>
    )

  return (
    <div className="attach-box">
      <span className="row-ico" aria-hidden>
        <Upload />
      </span>
      <div className="text">
        <strong>{t('Add files from Telegram')}</strong>
        <span className="muted small">{t('The bot waits for the files you send in your chat with it.')}</span>
      </div>
      <button type="button" onClick={start} disabled={state === 'starting'}>
        <Plus /> {t('Add files')}
      </button>
    </div>
  )
}

// The item kinds (document, photo, …) are dictionary keys themselves; an
// unknown kind falls through t() unchanged.
function kindIcon(k: string) {
  switch (k) {
    case 'photo':
      return Image
    case 'video':
    case 'animation':
      return Video
    case 'audio':
    case 'voice':
      return Music
    case 'link':
      return Link2
    default:
      return FileText
  }
}

// AddLinkBox adds a link item: an https address (an unlisted YouTube video, a
// course page) delivered to the buyer as a message with one button.
function AddLinkBox({ slug, onChanged }: { slug: string; onChanged: (c: Code) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [url, setUrl] = useState('')
  const [text, setText] = useState('')
  const [caption, setCaption] = useState('')
  const [busy, setBusy] = useState(false)

  async function add() {
    setBusy(true)
    try {
      onChanged(await codesApi.addLink(slug, { url: url.trim(), text: text.trim(), caption: caption.trim() }))
      toast('ok', t('Link added'))
      setUrl('')
      setText('')
      setCaption('')
      setOpen(false)
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  if (!open)
    return (
      <div className="attach-box">
        <span className="row-ico" aria-hidden>
          <Link2 />
        </span>
        <div className="text">
          <strong>{t('Add a link')}</strong>
          <span className="muted small">{t('A private YouTube link or any https address, delivered with a button.')}</span>
        </div>
        <button type="button" className="secondary" onClick={() => setOpen(true)}>
          <Plus /> {t('Add a link')}
        </button>
      </div>
    )
  return (
    <div className="attach-box link-form">
      <label className="field">
        <span className="field-label">{t('Link address')}</span>
        <input value={url} dir="ltr" placeholder="https://youtu.be/…" maxLength={2000} onChange={(e) => setUrl(e.target.value)} autoFocus />
      </label>
      <label className="field">
        <span className="field-label">{t('Button text')}</span>
        <input value={text} maxLength={40} placeholder={t('Watch on YouTube')} onChange={(e) => setText(e.target.value)} />
      </label>
      <label className="field">
        <span className="field-label">{t('Caption')}</span>
        <input value={caption} maxLength={MAX_CAPTION} onChange={(e) => setCaption(e.target.value)} />
      </label>
      <Notice kind="warn">{t('An unlisted YouTube link can be forwarded by a buyer. A video that is really private opens only for Google accounts you invited in YouTube.')}</Notice>
      <span className="row">
        <button type="button" className="secondary" disabled={busy} onClick={() => setOpen(false)}>
          <X /> {t('Cancel')}
        </button>
        <button type="button" disabled={busy || !url.trim().startsWith('https://')} onClick={add}>
          <Plus /> {t('Add a link')}
        </button>
      </span>
    </div>
  )
}
