import { useState } from 'react'
import { CircleCheck, Link2, Megaphone, Plus, Search } from 'lucide-react'
import { call } from '../../api/core'
import { locksApi, type CheckedChat, type LibLock, type LockMode } from '../../api/locks'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { MemberChannels } from '@kit/memberbot'
import { Field, Notice, useToast } from '@kit/ui'

type Kind = 'chat' | 'link'

// The "add a lock" card. A channel or group is looked up first, and the bot's
// admin rights are checked, before anything can be saved: a lock on a chat the
// bot cannot see would lock every user out.
export function AddLock({ canCheck, maxTitle, onAdded, onClose }: { canCheck: boolean; maxTitle: number; onAdded: (l: LibLock) => void; onClose: () => void }) {
  const { t } = useT()
  const toast = useToast()
  const [kind, setKind] = useState<Kind>('chat')
  const [ref, setRef] = useState('')
  const [checking, setChecking] = useState(false)
  const [found, setFound] = useState<CheckedChat | null>(null)
  const [err, setErr] = useState('')
  const [mode, setMode] = useState<LockMode>('mandatory')
  const [cap, setCap] = useState('')
  const [title, setTitle] = useState('')
  const [url, setUrl] = useState('')
  const [saving, setSaving] = useState(false)

  const capN = cap.trim() === '' ? 0 : Number(cap)
  const capOK = Number.isInteger(capN) && capN >= 0
  const linkOK = /^(https:\/\/|tg:\/\/)\S+$/.test(url.trim())

  async function check(of = ref) {
    setChecking(true)
    setErr('')
    setFound(null)
    try {
      const r = await locksApi.check(of.trim())
      setFound(r)
      setTitle(r.title)
      setUrl(r.url)
    } catch (e) {
      setErr(describe(e))
    } finally {
      setChecking(false)
    }
  }

  async function save() {
    setSaving(true)
    try {
      const l =
        kind === 'chat'
          ? await locksApi.add({ kind: 'chat', ref: ref.trim(), mode, title: title.trim(), url: url.trim(), member_cap: capN })
          : await locksApi.add({ kind: 'link', title: title.trim(), url: url.trim() })
      onAdded(l)
      toast('ok', t('Lock added'))
      onClose()
    } catch (e) {
      toast('error', t(describe(e)))
      setSaving(false)
    }
  }

  const canSave = kind === 'chat' ? found !== null && capOK && title.length <= maxTitle : linkOK && title.trim() !== '' && title.length <= maxTitle

  return (
    <section className="card" aria-labelledby="add-lock-h">
      <h2 id="add-lock-h">
        <Plus /> {t('Add a lock')}
      </h2>
      <div className="lk-kind" role="group" aria-label={t('Kind of lock')}>
        <button type="button" className="secondary" aria-pressed={kind === 'chat'} onClick={() => setKind('chat')}>
          <Megaphone /> {t('Channel or group')}
        </button>
        <button type="button" className="secondary" aria-pressed={kind === 'link'} onClick={() => setKind('link')}>
          <Link2 /> {t('Link button')}
        </button>
      </div>

      {kind === 'chat' && (
        <>
          {!canCheck && <Notice kind="warn">{t('This bot cannot check channels right now, so a channel or group cannot be added.')}</Notice>}
          <form
            className="lk-check"
            onSubmit={(e) => {
              e.preventDefault()
              if (ref.trim() && !checking && canCheck) check()
            }}
          >
            <Field label={t('Channel or group')} hint={t('@username, a chat id like -1001234567890, or a public t.me link. The bot must be an admin there.')}>
              <input
                className="ltr"
                dir="ltr"
                value={ref}
                placeholder="@mychannel"
                autoCapitalize="off"
                autoCorrect="off"
                onChange={(e) => {
                  setRef(e.target.value)
                  setFound(null)
                  setErr('')
                }}
              />
            </Field>
            <button type="submit" className="secondary" disabled={!ref.trim() || checking || !canCheck}>
              <Search /> {checking ? t('Checking…') : t('Check')}
            </button>
          </form>
          <MemberChannels
            call={call}
            onPick={(c) => {
              setRef(String(c.chat_id))
              void check(String(c.chat_id))
            }}
          />
          {err && <Notice kind="error">{t(err)}</Notice>}
          {found && (
            <div className="lk-found">
              <Notice kind="ok">
                <div className="lk-title">
                  <bdi>{found.title || found.chat_id}</bdi>
                </div>
                {t('The bot is an admin here.')} <code>{found.chat_id}</code>
                {found.url === '' && <div className="small">{t('This chat has no public link. Paste a join link below.')}</div>}
                {found.auto_link && <div className="small">{t('An invite link was created for the button.')}</div>}
              </Notice>
              <div className="field-row">
                <Field label={t('Button title')} hint={t('{a} of {b} characters', { a: n(title.length), b: n(maxTitle) })}>
                  <input value={title} maxLength={maxTitle} onChange={(e) => setTitle(e.target.value)} />
                </Field>
                <Field label={t('Join link')}>
                  <input className="ltr" dir="ltr" value={url} placeholder="https://t.me/…" onChange={(e) => setUrl(e.target.value)} />
                </Field>
              </div>
              <div className="field-row">
                <div className="field">
                  <span className="field-label" id="mode-l">
                    {t('Mode')}
                  </span>
                  <div className="lk-seg" role="group" aria-labelledby="mode-l">
                    <button type="button" aria-pressed={mode === 'mandatory'} onClick={() => setMode('mandatory')}>
                      {t('Mandatory')}
                    </button>
                    <button type="button" aria-pressed={mode === 'optional'} onClick={() => setMode('optional')}>
                      {t('Optional')}
                    </button>
                  </div>
                  <span className="hint">{mode === 'mandatory' ? t('Users must join before they get a file.') : t('Shown as a button; never blocks a file.')}</span>
                </div>
                <Field label={t('Member cap')} hint={t('Switch off after this many new members. Empty: no cap.')}>
                  <input type="number" min={0} inputMode="numeric" value={cap} onChange={(e) => setCap(e.target.value)} aria-invalid={!capOK} />
                </Field>
              </div>
            </div>
          )}
        </>
      )}

      {kind === 'link' && (
        <>
          <p className="lead">{t('A link button is shown to users but cannot be checked, so it never blocks a file.')}</p>
          <div className="field-row">
            <Field label={t('Button title')} hint={t('{a} of {b} characters', { a: n(title.length), b: n(maxTitle) })}>
              <input value={title} maxLength={maxTitle} onChange={(e) => setTitle(e.target.value)} />
            </Field>
            <Field label={t('Link')} hint={t('https://… or tg://')}>
              <input className="ltr" dir="ltr" value={url} placeholder="https://" aria-invalid={url !== '' && !linkOK} onChange={(e) => setUrl(e.target.value)} />
            </Field>
          </div>
        </>
      )}

      <div className="actions" style={{ justifyContent: 'flex-start' }}>
        <button type="button" disabled={!canSave || saving} onClick={save}>
          <CircleCheck /> {saving ? t('Saving…') : t('Add lock')}
        </button>
        <button type="button" className="secondary" onClick={onClose}>
          {t('Cancel')}
        </button>
      </div>
    </section>
  )
}
