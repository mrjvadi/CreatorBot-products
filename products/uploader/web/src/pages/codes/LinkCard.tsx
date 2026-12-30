import { useState } from 'react'
import { Link2, PencilLine, Send } from 'lucide-react'
import type { Code } from '../../api'
import { codesApi, deepLink } from '../../api/codes'
import { useT } from '@kit/i18n'
import { describe, n, navigate, rich } from '@kit/lib'
import { Prompt, useToast } from '@kit/ui'
import './codes.css'

// LinkCard shows the code's deep link with a copy button, and "send me this
// code": the files, delivered to the admin's own Telegram chat with no
// conditions checked and no delivery counted.
export function LinkCard({ code, botUsername, canEdit }: { code: Code; botUsername: string; canEdit: boolean }) {
  const { t } = useT()
  const toast = useToast()
  const link = code.named_links_only ? '' : deepLink(botUsername, code.slug)
  const [sending, setSending] = useState(false)
  const [renaming, setRenaming] = useState(false)

  async function rename(to: string) {
    setRenaming(false)
    try {
      const c = await codesApi.rename(code.slug, to.trim())
      toast('ok', t('Code renamed to {slug}', { slug: c.slug }))
      navigate(`/codes/${encodeURIComponent(c.slug)}`)
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }

  async function sendMe() {
    setSending(true)
    try {
      const r = await codesApi.sendMe(code.slug)
      if (r.sent > 0) toast('ok', t('{n} file(s) sent to your Telegram', { n: n(r.sent) }))
      if (r.skipped > 0) toast('error', t('{n} file(s) were uploaded with the bot’s previous token and were skipped', { n: n(r.skipped) }))
      if (r.failed > 0) toast('error', t('{n} file(s) could not be sent', { n: n(r.failed) }))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setSending(false)
    }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <Link2 /> {t('Link to share')}
          </h2>
          <p className="lead">{t('Anyone who opens this link gets the code from the bot, after the conditions you set.')}</p>
        </div>
      </div>
      {code.named_links_only ? (
        <p className="muted small">{t('The code’s own link is closed; only its named links work.')}</p>
      ) : link ? (
        <div className="url" tabIndex={0} aria-label={t('Link to share')}>
          {link}
        </div>
      ) : (
        <p className="muted small">{rich(t('The bot’s name is not known, so there is no link. Users can send it the code {slug} instead.'), { slug: <code>{code.slug}</code> })}</p>
      )}
      {canEdit && (
        <div className="linkbox-actions">
          {code.items > 0 && (
            <button type="button" className="secondary" onClick={sendMe} disabled={sending}>
              <Send /> {sending ? t('Sending…') : t('Send me this code')}
            </button>
          )}
          <button type="button" className="secondary" onClick={() => setRenaming(true)}>
            <PencilLine /> {t('Change the code')}
          </button>
        </div>
      )}
      {canEdit && code.items > 0 && <p className="muted small" style={{ margin: '8px 0 0' }}>{t('Sent to your Telegram without checking the conditions, and not counted as a delivery.')}</p>}
      <Prompt
        open={renaming}
        title={t('Change the code')}
        body={t('The new code replaces {slug}. Links and codes people already have stop working.', { slug: code.slug })}
        label={t('New code')}
        placeholder={code.slug}
        confirmLabel={t('Change the code')}
        onConfirm={rename}
        onClose={() => setRenaming(false)}
      />
    </section>
  )
}
