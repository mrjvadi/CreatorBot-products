import { useEffect, useState } from 'react'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { CopyButton } from '@kit/ui'
import { configsApi, type Preview as Line } from './api'
import { toHost, type Draft } from './draft'

const WAIT = 350

/** The line a sample customer would get, made by the server from the form as it is. */
export function Preview({ config, inbound, draft }: { config: number; inbound: string; draft: Draft }) {
  const { t } = useT()
  const [line, setLine] = useState<Line | null>(null)
  const [error, setError] = useState('')
  const key = JSON.stringify(draft)
  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      configsApi.preview(config, inbound, toHost(draft)).then(
        (l) => { if (live) { setLine(l); setError('') } },
        (e) => { if (live) setError(describe(e)) },
      )
    }, WAIT)
    return () => { live = false; clearTimeout(timer) }
    // the draft is compared by value
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [config, inbound, key])
  return (
    <div className="preview" aria-live="polite">
      <span className="field-label">{t('What the customer gets (sample account)')}</span>
      {error && <span className="warn-text small">{t(error)}</span>}
      {!error && line && (
        <>
          <div className="title"><bdi>{line.name}</bdi></div>
          <div className="meta" dir="ltr">{line.address}:{line.port}</div>
          <code dir="ltr">{line.line}</code>
          <CopyButton text={line.line} />
        </>
      )}
    </div>
  )
}
