// The names a sample customer's app would list for some texts, asked of the
// server once typing pauses. What was drawn before is kept.
import { useEffect, useState } from 'react'
import { useT } from '@kit/i18n'
import { subsApi, type InfoPreview } from './api'
import { byMeaning } from './variables'

export function useNames(texts: string[]) {
  const { t } = useT()
  const [drawn, setDrawn] = useState<Record<string, InfoPreview>>({})
  const [failed, setFailed] = useState(false)
  const missing = [...new Set(texts)].filter((x) => x && !drawn[x])
  const wanted = JSON.stringify(missing)
  useEffect(() => {
    setFailed(false)
    const ask: string[] = JSON.parse(wanted)
    if (!ask.length) return
    let stale = false
    const wait = setTimeout(() => {
      subsApi.preview(ask).then(
        (r) => !stale && setDrawn((old) => ({ ...old, ...Object.fromEntries(r.lines.map((line, i) => [ask[i], line])) })),
        () => !stale && setFailed(true),
      )
    }, 300)
    return () => { stale = true; clearTimeout(wait) }
  }, [wanted])
  const name = (text: string) => drawn[text]?.name || byMeaning(text, t)
  return { drawn, name, failed }
}
