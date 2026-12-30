// The 24-hour picture of the design page: one row per ad (or per weekday), a
// bar per window, a line for «now». Time runs the way the page reads: from the
// start side, so in Persian from the right.
import { n } from '@kit/lib'
import { useT } from '@kit/i18n'
import { clock, DAY_MINUTES, segmentsText, type Segment } from '../lib/schedule'

export type TimelineRow = {
  key: string | number
  label: string
  sub?: string
  segments: Segment[]
  /** 0..3: which of the four series colours. */
  tone: number
  /** The text on a wide bar. */
  bar?: string
  dim?: boolean
}

const HOURS = [0, 4, 8, 12, 16, 20, 24]
const pct = (m: number) => `${(m / DAY_MINUTES) * 100}%`

type Props = { rows: TimelineRow[]; nowMinute?: number; ariaLabel: string }

export function DayTimeline({ rows, nowMinute, ariaLabel }: Props) {
  const { t } = useT()
  return (
    <div className="tl" role="group" aria-label={ariaLabel}>
      {rows.map((r) => (
        <div key={r.key} className={'tl-row' + (r.dim ? ' dim' : '')}>
          <div className="tl-label">
            <b>{r.label}</b>
            {r.sub && <small>{r.sub}</small>}
          </div>
          <div className="tl-bar" aria-hidden>
            {r.segments.map((s) => {
              const text = `${r.bar ?? r.label}: ${clock(s.from)} → ${s.to >= DAY_MINUTES ? clock(0) : clock(s.to)}`
              return (
                <i key={s.from} className={'tl-seg c' + r.tone} style={{ insetInlineStart: pct(s.from), inlineSize: pct(s.to - s.from) }} title={text}>
                  {s.to - s.from >= 200 && <span>{r.bar ?? r.label}</span>}
                </i>
              )
            })}
            {nowMinute !== undefined && <i className="tl-now-in" style={{ insetInlineStart: pct(nowMinute) }} />}
          </div>
          <p className="tl-words">{segmentsText(r.segments, t)}</p>
        </div>
      ))}
      <div className="tl-row tl-axis" aria-hidden>
        <div />
        <div className="tl-hours">
          {HOURS.map((h) => (
            <span key={h} style={{ insetInlineStart: pct(h * 60) }}>
              {n(h)}
            </span>
          ))}
        </div>
      </div>
      {nowMinute !== undefined && (
        <div className="tl-lane" aria-hidden>
          <i className="tl-now" style={{ insetInlineStart: pct(nowMinute) }}>
            <span>{t('Now')}</span>
          </i>
        </div>
      )}
    </div>
  )
}
