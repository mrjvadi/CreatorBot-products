import { Loader2, Send } from 'lucide-react'
import '@kit/bottext/keyboard/keyboard.css'
import { EmojiCall } from '@kit/bottext/emojiContext'
import { TextEditor } from '@kit/bottext/TextEditor'
import { useT } from '@kit/i18n'
import { n, navigate, useLoad } from '@kit/lib'
import { Field, Notice, PageHead, Skeleton, Switch } from '@kit/ui'
import { call } from '../../../api'
import { bannerApi, type Banner } from '../../../bannerApi'
import { ButtonsBuilder } from './ButtonsBuilder'
import { ChatPreview } from './ChatPreview'
import { FileField } from './FileField'
import { useComposer } from './useComposer'
import './compose.css'

function Composer({ banner, reload }: { banner: Banner | null; reload?: () => void }) {
  const { t } = useT()
  const c = useComposer(banner, (saved) => navigate(`/banners/${saved.id}/send`))
  const item = { key: 'banner', group: '', title: t('Text of the post'), when: '', default: '', value: null, max: c.max, required: [], vars: [] }
  return (
    // Both the text and a button's icon are chosen with the picker.
    <EmojiCall.Provider value={call}>
      <div className="cmp">
        <form className="card cmp-form" noValidate onSubmit={(e) => { e.preventDefault(); void c.save() }}>
          <Field label={t('Banner name')} hint={t('Only admins see it.')}>
            <input type="text" dir="auto" maxLength={64} value={c.name} onChange={(e) => c.setName(e.target.value)} />
          </Field>
          <div className="cmp-part">
            <TextEditor embedded emojiPlace="channel" item={item} edit={{ value: c.source, hidden: false }} busy={c.busy} onEdit={(e) => c.setSource(e.value ?? '')} />
            <p className={'hint' + (c.length > c.max ? ' bt-over' : '')}>{t('{used} of {max} characters', { used: n(c.length), max: n(c.max) })}</p>
            {c.hasEmoji && <p className="hint">{t('In channels, premium emoji show as plain emoji for now.')}</p>}
          </div>
          <FileField value={c.file} onChange={c.setFile} />
          <ButtonsBuilder keys={c.keys} onChange={c.setKeys} />
          {!banner && <Switch label={t('Try to keep premium emoji')} hint={t('Used only where the sender can. It is not promised.')} checked={c.premium} onChange={c.setPremium} />}
          {c.error && <Notice kind="error" retry={c.stale ? reload : undefined}>{t(c.error)}</Notice>}
          <button type="submit" disabled={c.busy}>
            {c.busy ? <Loader2 className="spin" aria-hidden /> : <Send aria-hidden />} {t('Save and send me a preview')}
          </button>
        </form>
        <ChatPreview source={c.source} media={c.media} buttons={c.rows} />
      </div>
    </EmojiCall.Provider>
  )
}

export function NewComposePage() {
  const { t } = useT()
  return (
    <div className="page-stack">
      <PageHead title={t('Make a banner')} back={{ to: '/banners', label: t('Banners') }} sub={t('Write the post here; the bot sends it to you as it will look.')} />
      <Composer banner={null} />
    </div>
  )
}

export function EditComposePage({ id }: { id: number }) {
  const { t } = useT()
  const [b, reload] = useLoad(() => bannerApi.banner(id), [id])
  return (
    <div className="page-stack">
      <PageHead title={t('The post of the banner')} back={{ to: `/banners/${id}`, label: t('Banner') }} />
      {b.state === 'loading' && <Skeleton rows={5} />}
      {b.state === 'error' && <Notice kind="error" retry={reload}>{t(b.error)}</Notice>}
      {b.state === 'ok' && (
        <>
          {!b.data.content && <Notice kind="warn">{t('This banner was made in the bot and its post is not saved here. What you write replaces it.')}</Notice>}
          <Composer key={b.data.version} banner={b.data} reload={reload} />
        </>
      )}
    </div>
  )
}
