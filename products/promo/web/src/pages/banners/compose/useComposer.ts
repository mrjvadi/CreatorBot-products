// The composer's state, from a new post or a banner's saved one, and the save.
import { useEffect, useMemo, useState } from 'react'
import { fromEntities, toEntities } from '@kit/bottext/rich/entities'
import { ApiError } from '../../../api'
import { bannerApi, type Banner } from '../../../bannerApi'
import { composeProblem, MAX_CAPTION, MAX_TEXT, toKeys, toRows, type Keys } from '../../../lib/composer'
import { cleanRows } from '../../../lib/buttonRows'
import type { PreviewMedia } from './ChatPreview'
import type { Attached } from './FileField'

export function useComposer(banner: Banner | null, onSaved: (b: Banner) => void) {
  const content = banner?.content
  const [name, setName] = useState(banner?.name ?? '')
  const [source, setSource] = useState(() => (content ? fromEntities(content.text, content.entities) : ''))
  const [file, setFile] = useState<Attached>(content?.media_kind ? { kept: content.media_kind } : null)
  const [keys, setKeys] = useState<Keys>(() => toKeys(banner?.buttons ?? []))
  const [premium, setPremium] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [stale, setStale] = useState(false)

  const url = useMemo(() => (file && 'file' in file ? URL.createObjectURL(file.file) : ''), [file])
  useEffect(() => () => void (url && URL.revokeObjectURL(url)), [url])
  let media: PreviewMedia = null
  if (file && 'file' in file) media = { kind: file.kind, url, name: file.file.name }
  else if (file && banner) media = { kind: file.kept, url: `api/banners/${banner.id}/file` }

  const post = toEntities(source)
  const max = file ? MAX_CAPTION : MAX_TEXT

  async function save() {
    const buttons = cleanRows(toRows(keys))
    const problem = composeProblem(name, post.text, file !== null, buttons)
    setError(problem ?? '')
    if (problem) return
    setBusy(true)
    const fresh = file && 'file' in file ? file : null
    const input = { name: name.trim(), ...post, buttons, premium, kind: fresh ? fresh.kind : ('' as const) }
    try {
      const saved = banner
        ? await bannerApi.composeContent(banner.id, { ...input, version: banner.version, keep_file: file !== null && !fresh }, fresh?.file ?? null)
        : await bannerApi.composeBanner(input, fresh?.file ?? null)
      onSaved(saved)
    } catch (e) {
      const api = e instanceof ApiError ? e : null
      setStale(api?.code === 'stale' || api?.code === 'conflict')
      setError(api?.message ?? 'Something went wrong')
    } finally {
      setBusy(false)
    }
  }

  return {
    name, setName, source, setSource, file, setFile, keys, setKeys, premium, setPremium,
    busy, error, stale, save, media, max, length: post.text.length, rows: toRows(keys),
    hasEmoji: post.entities.some((e) => e.type === 'custom_emoji'),
  }
}
