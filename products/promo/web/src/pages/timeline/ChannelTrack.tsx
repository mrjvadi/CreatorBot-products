import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import type { TimelineEntry } from '../../bannerApi'
import { minuteOf } from '../../lib/day'
import { clock, DAY_MINUTES } from '../../lib/schedule'
import { lookOf, type ChannelGroup } from '../../lib/slotState'

const HOURS = [0, 4, 8, 12, 16, 20, 24]
const pct = (m: number) => `${(Math.min(DAY_MINUTES, Math.max(0, m)) / DAY_MINUTES) * 100}%`

/** One channel: a 24-hour strip for the overview and the sends as rows for the details. */
export function ChannelTrack({ group, day }: { group: ChannelGroup; day: string }) {
  const { t } = useT()
  return (
    <section className="card track">
      <details open={group.items.length <= 8}>
        <summary>
          <b>{group.title}</b>
          <span className="pill">{t('{n} sends', { n: n(group.items.length) })}</span>
        </summary>
        <div className="strip" aria-hidden>
          {group.items.map((e, i) => {
            const a = minuteOf(day, e.at), b = minuteOf(day, e.end)
            return <i key={i} className={'slot st-' + lookOf(e.state).key} title={`${e.banner.name} · ${t(lookOf(e.state).label)}`} style={{ insetInlineStart: pct(a), inlineSize: `max(6px, calc(${pct(b)} - ${pct(a)}))` }} />
          })}
        </div>
        <div className="strip-hours" aria-hidden>{HOURS.map((h) => <span key={h} style={{ insetInlineStart: `${(h / 24) * 100}%` }}>{clock(h * 60)}</span>)}</div>
        <ul className="slot-list">
          {group.items.map((e, i) => <SlotRow key={i} e={e} day={day} />)}
        </ul>
      </details>
    </section>
  )
}

function SlotRow({ e, day }: { e: TimelineEntry; day: string }) {
  const { t } = useT()
  const look = lookOf(e.state)
  return (
    <li>
      <b className="ltr-num">{clock(minuteOf(day, e.at))}<span className="muted"> – </span>{clock(minuteOf(day, e.end))}</b>
      <span className="grow"><b>{e.banner.name}</b><small className="muted">{e.campaign.name}</small></span>
      <span className={'pill st-' + look.key}><look.icon aria-hidden /> {t(look.label)}</span>
    </li>
  )
}
