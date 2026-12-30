import { useEffect, useState } from 'react'
import { Eye, Link2Off, PenLine, Plus, Save, ShieldCheck, Trash2, BellRing } from 'lucide-react'
import { deliveryApi, type DeliverySettings, type DeliverySettingsView, type PreviewChat } from '../../api/delivery'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Link, describe, n, rich, useLoad } from '@kit/lib'
import { Confirm, Field, Notice, PageHead, Skeleton, Switch, useToast } from '@kit/ui'
import './delivery.css'

// Delivery settings: the signature, new-code defaults, the auto-delete notice
// and the preview chats. Each has a bot command twin (/signature /defaults
// /removelinks /warn /preview).

export function DeliveryPage() {
  const { t } = useT()
  const [s, reload, setS] = useLoad(() => deliveryApi.settings(), [])
  if (s.state === 'loading') return <Skeleton rows={6} />
  if (s.state === 'error') return <Notice kind="error" retry={reload}>{t(s.error)}</Notice>
  return <Form s={s.data} onSaved={setS} />
}

function pick(v: DeliverySettingsView): DeliverySettings {
  return {
    signature: v.signature,
    signature_on: v.signature_on,
    remove_links: v.remove_links,
    default_protect: v.default_protect,
    default_autodelete_seconds: v.default_autodelete_seconds ?? (v.default_autodelete_min ?? 0) * 60,
    warn_text: v.warn_text,
    warn_off: v.warn_off,
    warn_keep: v.warn_keep,
  }
}

function Form({ s, onSaved }: { s: DeliverySettingsView; onSaved: (s: DeliverySettingsView) => void }) {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [f, setF] = useState<DeliverySettings>(pick(s))
  const [busy, setBusy] = useState(false)
  useEffect(() => setF(pick(s)), [s])
  const set = <K extends keyof DeliverySettings>(k: K, v: DeliverySettings[K]) => setF((x) => ({ ...x, [k]: v }))
  const dirty = JSON.stringify(f) !== JSON.stringify(pick(s))
  const canEdit = me.perms.settings

  async function save() {
    setBusy(true)
    try {
      onSaved(await deliveryApi.saveSettings(f))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  const sampleSignature = f.signature.replaceAll('{code}', 'summer24').replaceAll('{count}', n(3)).replaceAll('{downloads}', n(128))

  return (
    <div className="page-stack">
      <PageHead title={t('Delivery')} sub={t('How files look when they reach users, and what new codes start with.')} />

      <fieldset disabled={!canEdit || busy} className="grid dlv-form">
        <section className="card span-6">
          <h2>
            <PenLine /> {t('Signature')}
          </h2>
          <p className="lead">{t('A line added under the last file of every delivery, such as your channel name.')}</p>
          <div className="rows">
            <Switch checked={f.signature_on} onChange={(v) => set('signature_on', v)} label={t('Add the signature')} />
          </div>
          <div className="dlv-chips" style={{ marginTop: 10 }} aria-label={t('Placeholders')}>
            <code>{'{code}'}</code>
            <code>{'{count}'}</code>
            <code>{'{downloads}'}</code>
          </div>
          <Field label={t('Signature text')} hint={t('{code} is the code, {count} the number of files, {downloads} how many times it was delivered.')}>
            <textarea rows={3} maxLength={s.max_signature} value={f.signature} onChange={(e) => set('signature', e.target.value)} />
          </Field>
          {f.signature_on && f.signature.trim() && <Sample text={sampleSignature} />}
          <div className="rows">
            <Switch checked={f.remove_links} onChange={(v) => set('remove_links', v)} label={t('Strip links from captions')} hint={t('Applies to files uploaded from now on: web addresses, t.me links and @mentions are removed.')} />
          </div>
        </section>

        <section className="card span-6">
          <h2>
            <ShieldCheck /> {t('New codes start with')}
          </h2>
          <p className="lead">{t('Only codes created from now on. Codes that already exist keep their own settings.')}</p>
          <div className="rows">
            <Switch checked={f.default_protect} onChange={(v) => set('default_protect', v)} label={t('Forward lock')} hint={t('Users cannot forward or save the files.')} />
          </div>
          <div style={{ marginTop: 12 }}>
            <Field label={t('Auto-delete (seconds)')} hint={t('0 keeps the files; at most 172800 (48 hours).')}>
              <input
                type="number"
                min={0}
                max={172800}
                inputMode="numeric"
                value={f.default_autodelete_seconds}
                onChange={(e) => set('default_autodelete_seconds', Math.max(0, Math.min(172800, parseInt(e.target.value, 10) || 0)))}
                style={{ maxWidth: 180 }}
              />
            </Field>
          </div>
        </section>

        <section className="card span-12">
          <h2>
            <BellRing /> {t('Auto-delete notice')}
          </h2>
          <p className="lead">{t('When a code deletes its files automatically, the bot first tells the user.')}</p>
          <div className="grid" style={{ gap: 16 }}>
            <div className="span-6">
              <div className="rows">
                <Switch checked={!f.warn_off} onChange={(v) => set('warn_off', !v)} label={t('Send the notice')} hint={t('Off: files simply disappear with no warning.')} />
                <Switch checked={f.warn_keep} onChange={(v) => set('warn_keep', v)} disabled={f.warn_off} label={t('Keep the notice')} hint={t('The notice stays in the chat after the files are deleted.')} />
              </div>
            </div>
            <div className="span-6">
              <p className="hint">{t('The words of the notice are on the "Texts and buttons" page.')}</p>
              <Link to="/texts" className="btn secondary">{t('Edit the notice text')}</Link>
            </div>
          </div>
        </section>
      </fieldset>

      <PreviewChats canEdit={canEdit} />

      {canEdit && dirty && (
        <div className="savebar" role="status">
          <span className="savebar-msg">
            <span className="dot" /> {t('Unsaved changes')}
          </span>
          <div className="savebar-actions">
            <button type="button" className="secondary" disabled={busy} onClick={() => setF(pick(s))}>
              {t('Discard')}
            </button>
            <button type="button" onClick={save} disabled={busy}>
              <Save /> {t('Save')}
            </button>
          </div>
        </div>
      )}
    </div>
  )
}

// Sample shows how the text will look in the chat, in a message bubble.
function Sample({ text }: { text: string }) {
  const { t } = useT()
  return (
    <div className="dlv-sample">
      <span className="label">{t('Example')}</span>
      <div className="dlv-bubble">
        <bdi>{text}</bdi>
      </div>
    </div>
  )
}

function PreviewChats({ canEdit }: { canEdit: boolean }) {
  const { t } = useT()
  const toast = useToast()
  const [list, reloadList, setList] = useLoad(() => deliveryApi.previews(), [])
  const [chat, setChat] = useState('')
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const [drop, setDrop] = useState<PreviewChat | null>(null)
  const chatId = Number(chat)
  const valid = chat.trim() !== '' && Number.isInteger(chatId) && chatId !== 0

  async function add() {
    setBusy(true)
    try {
      setList(await deliveryApi.addPreview(chatId, title.trim()))
      setChat('')
      setTitle('')
      toast('ok', t('Preview chat added'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  async function remove(p: PreviewChat) {
    setDrop(null)
    setBusy(true)
    try {
      await deliveryApi.removePreview(p.chat_id)
      if (list.state === 'ok') setList(list.data.filter((x) => x.chat_id !== p.chat_id))
      toast('ok', t('Deleted'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card">
      <h2>
        <Eye /> {t('Preview chats')}
      </h2>
      <p className="lead">
        {rich(t('Channels where you can show a code before selling it. The bot must be an admin there with permission to post. Send a preview from a code’s page, or with {cmd}.'), {
          cmd: <code>/preview send &lt;code&gt;</code>,
        })}
      </p>
      {list.state === 'loading' && <Skeleton rows={2} />}
      {list.state === 'error' && <Notice kind="error" retry={reloadList}>{t(list.error)}</Notice>}
      {list.state === 'ok' &&
        (list.data.length === 0 ? (
          <p className="muted small" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Link2Off size={16} aria-hidden /> {t('No preview chat yet.')}
          </p>
        ) : (
          <ul className="dlv-previews">
            {list.data.map((p) => (
              <li key={p.chat_id}>
                <span className="grow">{p.title || <span className="muted">{t('no title')}</span>}</span>
                <code>{p.chat_id}</code>
                {canEdit && (
                  <button type="button" className="ghost icon" disabled={busy} onClick={() => setDrop(p)} aria-label={t('Delete') + ' ' + p.chat_id} title={t('Delete')}>
                    <Trash2 />
                  </button>
                )}
              </li>
            ))}
          </ul>
        ))}
      {canEdit && (
        <form
          className="dlv-add"
          onSubmit={(e) => {
            e.preventDefault()
            if (valid) void add()
          }}
        >
          <Field label={t('Chat id')}>
            <input className="ltr" placeholder="-1001234567890" inputMode="numeric" value={chat} onChange={(e) => setChat(e.target.value.replace(/[^-\d]/g, ''))} />
          </Field>
          <Field label={t('Title (optional)')}>
            <input value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} />
          </Field>
          <div className="field">
            <button type="submit" disabled={busy || !valid}>
              <Plus /> {t('Add')}
            </button>
          </div>
        </form>
      )}
      <Confirm
        open={drop !== null}
        title={t('Remove this preview chat?')}
        body={drop ? `${drop.title || drop.chat_id}` : ''}
        confirmLabel={t('Remove')}
        onConfirm={() => drop && remove(drop)}
        onClose={() => setDrop(null)}
      />
    </section>
  )
}
