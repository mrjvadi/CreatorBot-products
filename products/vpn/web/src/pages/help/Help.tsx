import { useState } from 'react'
import { useT } from '@kit/i18n'
import { Empty, PageHead } from '@kit/ui'
import { SearchBox } from '../../components/bits'
import { HELP } from '../../help'

/** Matches in either language, ignoring the Arabic forms of «ی» and «ک». */
const fold = (s: string) => s.toLowerCase().replace(/ي/g, 'ی').replace(/ك/g, 'ک').replace(/‌/g, ' ')

export function HelpPage() {
  const { t } = useT()
  const [q, setQ] = useState('')
  const rows = Object.entries(HELP).filter(([, h]) => fold([t(h.title), t(h.text), h.title, h.text].join(' ')).includes(fold(q.trim())))
  return (
    <div className="page-stack">
      <PageHead title={t('Help')} />
      <SearchBox value={q} onChange={setQ} placeholder={t('Search the help')} />
      {rows.length === 0 ? <Empty title={t('Nothing found')} /> : (
        <section className="card">
          {rows.map(([id, h]) => (
            <details key={id} className="endpoint" open={!!q.trim()}>
              <summary><b>{t(h.title)}</b></summary>
              <p>{t(h.text)}</p>
            </details>
          ))}
        </section>
      )}
    </div>
  )
}
