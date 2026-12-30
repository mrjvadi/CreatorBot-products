// Who provides one channel's join link, folded away until asked for.

import { useState } from 'react'
import { ChevronDown, ChevronUp, Link2, Loader2 } from 'lucide-react'
import { LinkSource, type Source } from '@kit/features'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { useToast } from '@kit/ui'
import { api, type Channel, type ChannelChange } from '../../api'

type Props = { channel: Channel; onChange: (c: Channel) => void }

export function ChannelLink({ channel: c, onChange }: Props) {
  const { t } = useT()
  const [open, setOpen] = useState(false)
  return (
    <div className="channel-link">
      <button type="button" className="ghost" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Link2 aria-hidden /> {t('Join link of the channel')}
        <span className="pill">{c.link_source === 'bot' ? t('Made by the bot') : t('Your own')}</span>
        {open ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
      </button>
      {open && <LinkForm channel={c} onChange={onChange} />}
    </div>
  )
}

function LinkForm({ channel: c, onChange }: Props) {
  const { t } = useT()
  const toast = useToast()
  const [source, setSource] = useState<Source>(c.link_source)
  const [url, setUrl] = useState(c.link_source === 'own' ? c.link_url : '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const stored = c.link_source === 'bot'
  const changed = source !== c.link_source || (source === 'own' && url.trim() !== c.link_url)
  const incomplete = source === 'own' && !url.trim()

  async function save(change: ChannelChange) {
    setBusy(true)
    setError('')
    try {
      const r = await api.patchChannel(c.chat_id, change)
      toast('ok', t(r.public ? 'The bot may not invite here, so the public address is used.' : 'Saved'))
      onChange(r.channel)
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <LinkSource
        source={source}
        onSource={setSource}
        url={url}
        onUrl={setUrl}
        busy={busy}
        requests={c.accept_requests}
        current={stored ? c.link_url : undefined}
        onRenew={stored ? () => void save({ renew_link: true }) : undefined}
        error={error}
      />
      {changed && (
        <button type="button" disabled={busy || incomplete} onClick={() => void save({ link_source: source, link_url: source === 'own' ? url.trim() : undefined })}>
          {busy && <Loader2 className="spin" aria-hidden />} {t('Save')}
        </button>
      )}
    </>
  )
}
