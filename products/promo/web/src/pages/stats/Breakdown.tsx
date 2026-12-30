import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Empty } from '@kit/ui'

type Row = { key: string | number; name: string; joined: number; left: number }

/** A table of joins and leaves per button or per bot, biggest first. */
export function Breakdown({ title, first, rows }: { title: string; first: string; rows: Row[] }) {
  const { t } = useT()
  const sorted = [...rows].sort((a, b) => b.joined - a.joined)
  return (
    <section className="card pad-0">
      <div className="card-head pad">
        <h2>{title}</h2>
      </div>
      {sorted.length === 0 ? (
        <Empty title={t('No joins in this period')} />
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{first}</th>
                <th className="num">{t('Joined')}</th>
                <th className="num">{t('Left')}</th>
              </tr>
            </thead>
            <tbody>
              {sorted.map((r) => (
                <tr key={r.key}>
                  <td className="wrap">{r.name}</td>
                  <td className="num">{n(r.joined)}</td>
                  <td className="num">{n(r.left)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
