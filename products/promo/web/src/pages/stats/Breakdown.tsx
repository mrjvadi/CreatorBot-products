import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Empty } from '@kit/ui'

type Row = { key: string | number; name: string; joined: number; left: number }

/** A table of joins and leaves per button or per bot, biggest first. */
export function Breakdown({ title, first, rows }: { title: string; first: string; rows: Row[] }) {
  const { t } = useT()
  const sorted = [...rows].sort((a, b) => b.joined - a.joined)
  return (
    <section className="card">
      <div className="card-head">
        <h2>{title}</h2>
      </div>
      {sorted.length === 0 ? (
        <Empty title={t('No joins in this period')} />
      ) : (
        <div className="pr-grid">
          {sorted.map((r) => (
            <section key={r.key} className="card">
              <div className="pr-title">{r.name}</div>
              <dl className="pr-facts">
                <div><dt>{first}</dt><dd>{r.name}</dd></div>
                <div><dt>{t('Joined')}</dt><dd>{n(r.joined)}</dd></div>
                <div><dt>{t('Left')}</dt><dd>{n(r.left)}</dd></div>
              </dl>
            </section>
          ))}
        </div>
      )}
    </section>
  )
}
