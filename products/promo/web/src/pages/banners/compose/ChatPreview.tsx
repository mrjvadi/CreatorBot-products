// How the post looks in a chat, light or dark.
import { useState } from 'react'
import { FileText, Moon, Sun } from 'lucide-react'
import '@kit/bottext/bottext.css'
import type { NodeData } from '@kit/bottext/api'
import { Keys } from '@kit/bottext/phone/Bubble'
import { Tree } from '@kit/bottext/phone/Tree'
import { parse, type Tree as Rich } from '@kit/bottext/rich/source'
import { useT } from '@kit/i18n'
import type { ButtonRows, MediaKind } from '../../../bannerApi'

export type PreviewMedia = { kind: MediaKind; url: string; name?: string } | null

function nodes(tree: Rich): NodeData[] {
  return tree.map((x): NodeData => {
    if (x.t === 'text') return { type: 'text', text: x.text }
    if (x.t === 'emoji') return { type: 'emoji', name: x.id, text: x.alt }
    if (x.t === 'el') return { type: 'el', tag: x.tag, href: x.href, host: x.href, children: nodes(x.children) }
    return { type: 'text', text: `{${x.name}}` }
  })
}

function Media({ media }: { media: NonNullable<PreviewMedia> }) {
  const { t } = useT()
  if (media.kind === 'photo') return <img className="cmp-media" src={media.url} alt={t('The photo of the post')} />
  if (media.kind === 'video' || media.kind === 'animation')
    return <video className="cmp-media" src={media.url} muted playsInline controls={media.kind === 'video'} autoPlay={media.kind === 'animation'} loop={media.kind === 'animation'} />
  return (
    <span className="cmp-doc">
      <FileText aria-hidden /> <bdi>{media.name ?? t('File')}</bdi>
    </span>
  )
}

export function ChatPreview({ source, media, buttons }: { source: string; media: PreviewMedia; buttons: ButtonRows }) {
  const { t } = useT()
  const [dark, setDark] = useState(false)
  const rows = buttons.map((row, r) => row.map((b, i) => ({ key: `${r}.${i}`, to: '', label: b.text || t('New button'), style: b.style, icon: b.icon_custom_emoji_id })))
  return (
    <section className="cmp-preview" aria-label={t('Preview')}>
      <header>
        <h2>{t('Preview')}</h2>
        <button type="button" className="ghost sm" aria-pressed={dark} onClick={() => setDark((d) => !d)}>
          {dark ? <Sun aria-hidden /> : <Moon aria-hidden />} {dark ? t('Light') : t('Dark')}
        </button>
      </header>
      <div className="bt-phone cmp-phone" data-theme={dark ? 'dark' : 'light'}>
        <div className="bt-msg bt-bot">
          <div className="bt-bubble">
            {media && <Media media={media} />}
            {source !== '' && (
              <div className="bt-body" dir="auto">
                <Tree nodes={nodes(parse(source) ?? [{ t: 'text', text: source }])} vars={[]} editing={false} onLink={() => {}} />
              </div>
            )}
            {source === '' && !media && <p className="cmp-none">{t('The post is empty')}</p>}
          </div>
          <Keys preview={{ texts: {}, buttons: {}, problems: {} }} rows={rows} picked={() => false} onKey={() => {}} />
        </div>
      </div>
    </section>
  )
}
