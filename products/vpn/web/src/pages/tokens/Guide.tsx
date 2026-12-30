import { useT } from '@kit/i18n'
import { CopyButton } from '@kit/ui'
import type { Endpoint, TokenInfo } from '../../opsApi'

/** A ready curl command; the token stays a placeholder the reader fills. */
function curl(base: string, e: Endpoint): string {
  const url = base + e.path.replace('{id}', '123')
  const head = `curl -H "Authorization: Bearer $TOKEN"`
  if (e.method === 'GET') return `${head} "${url}"`
  return `${head} -X ${e.method} -H "Content-Type: application/json" -d '${e.example}' "${url}"`
}

export function Guide({ info }: { info: TokenInfo }) {
  const { t, lang } = useT()
  const base = info.base_url || 'https://<public-address>/api/v1'
  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>{t('Guide')}</h2>
          <p className="lead">{t('Send the token in the Authorization header. Too many requests answer 429; wait and retry.')}</p>
        </div>
      </div>
      <code className="code-line">{base}</code>
      <code className="code-line">Authorization: Bearer $TOKEN</code>
      <CopyButton text={base} label={t('Copy the address')} />
      {info.endpoints.map((e) => (
        <details key={e.method + e.path} className="endpoint">
          <summary>
            <span className={'pill ' + (e.method === 'GET' ? 'info' : 'warn')} dir="ltr">{e.method}</span>
            <code dir="ltr">{e.path}</code>
            <span className="muted small">{lang === 'fa' ? e.fa : e.en}</span>
          </summary>
          <code className="code-line">{curl(base, e)}</code>
          <CopyButton text={curl(base, e)} label={t('Copy')} />
        </details>
      ))}
    </section>
  )
}
