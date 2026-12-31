import { useState } from 'react'
import { CalendarX2 } from 'lucide-react'
import { bannerApi } from '../../bannerApi'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { today } from '../../lib/day'
import { countByState, groupByChannel } from '../../lib/slotState'
import { ChannelTrack } from './ChannelTrack'
import { DayPicker } from './DayPicker'
import { StateLegend } from './StateLegend'

export function TimelinePage() {
  const { t } = useT()
  const me = useMe()
  const now = today(Date.now())
  const [day, setDay] = useState(now)
  const [campaign, setCampaign] = useState(0)
  const [channel, setChannel] = useState(0)
  const [options] = useLoad(async () => {
    const [campaigns, chats] = await Promise.all([bannerApi.campaigns(), me.perms.channels ? bannerApi.chats() : Promise.resolve([])])
    return { campaigns, chats }
  }, [])
  const [plan, reload] = useLoad(() => bannerApi.timeline({ day, campaign, channel }), [day, campaign, channel])
  const items = plan.state === 'ok' ? plan.data.items : []
  const groups = groupByChannel(items)

  return (
    <div className="page-stack">
      <PageHead title={t('Day plan')} sub={t('Every send of the day by channel. Hours are in Tehran time.')}>
        <DayPicker day={day} today={now} onChange={setDay} />
      </PageHead>
      <div className="toolbar">
        <select aria-label={t('Campaign')} value={campaign} onChange={(e) => setCampaign(Number(e.target.value))}>
          <option value={0}>{t('All campaigns')}</option>
          {options.state === 'ok' && options.data.campaigns.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
        </select>
        {options.state === 'ok' && options.data.chats.length > 0 && (
          <select aria-label={t('Channel')} value={channel} onChange={(e) => setChannel(Number(e.target.value))}>
            <option value={0}>{t('All channels')}</option>
            {options.data.chats.map((c) => <option key={c.chat_id} value={c.chat_id}>{c.title}</option>)}
          </select>
        )}
      </div>
      <StateLegend counts={countByState(items)} />
      {plan.state === 'loading' && <Skeleton rows={5} />}
      {plan.state === 'error' && <Notice kind="error" retry={reload}>{t(plan.error)}</Notice>}
      {plan.state === 'ok' && groups.length === 0 && (
        <Empty title={t('Nothing is sent on this day')} icon={CalendarX2}><p className="muted small">{t('No running campaign has a send here. Try another day or clear the filters.')}</p></Empty>
      )}
      {plan.state === 'ok' && groups.length > 0 && (
        <div className="pr-grid wide">
          {groups.map((g) => <ChannelTrack key={g.chatId} group={g} day={plan.data.day} />)}
        </div>
      )}
    </div>
  )
}
