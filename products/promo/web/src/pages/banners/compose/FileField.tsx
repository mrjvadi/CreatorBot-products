import { useRef, useState } from 'react'
import { Paperclip, X } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Switch } from '@kit/ui'
import type { MediaKind } from '../../../bannerApi'
import { kindOf, MAX_FILE } from '../../../lib/composer'

/** The post's file: a new one, the one the banner has, or none. */
export type Attached = { file: File; kind: MediaKind } | { kept: MediaKind } | null

const NAMES: Record<MediaKind, string> = { photo: 'Photo', video: 'Video', animation: 'GIF', document: 'File' }

export function FileField({ value, onChange }: { value: Attached; onChange: (v: Attached) => void }) {
  const { t } = useT()
  const input = useRef<HTMLInputElement>(null)
  const [tooBig, setTooBig] = useState(false)
  const pick = (file: File | undefined) => {
    if (!file) return
    setTooBig(file.size > MAX_FILE)
    if (file.size <= MAX_FILE) onChange({ file, kind: kindOf(file, false) })
  }
  const fresh = value && 'file' in value ? value : null
  const canBeMedia = fresh && kindOf(fresh.file, false) !== 'document'
  return (
    <fieldset className="cmp-part">
      <legend>{t('Photo, video or file')}</legend>
      <input ref={input} type="file" hidden onChange={(e) => { pick(e.target.files?.[0]); e.target.value = '' }} />
      <div className="btn-row">
        {value && (
          <span className="pill">
            {t(NAMES['kept' in value ? value.kept : value.kind])}
            {fresh && <bdi className="cmp-file">{fresh.file.name}</bdi>}
          </span>
        )}
        <button type="button" className="secondary sm" onClick={() => input.current?.click()}>
          <Paperclip aria-hidden /> {value ? t('Change the file') : t('Choose a file')}
        </button>
        {value && (
          <button type="button" className="ghost sm" onClick={() => onChange(null)}>
            <X aria-hidden /> {t('Without a file')}
          </button>
        )}
      </div>
      {canBeMedia && (
        <Switch label={t('Send it as a file')} checked={fresh.kind === 'document'} onChange={(on) => onChange({ file: fresh.file, kind: kindOf(fresh.file, on) })} />
      )}
      {tooBig && <p className="field-error" role="alert">{t('The file is larger than {n} MB', { n: n(MAX_FILE / 1024 / 1024) })}</p>}
    </fieldset>
  )
}
