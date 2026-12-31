import { Bot as BotIcon } from 'lucide-react'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { BotCard } from './BotCard'
import { MemberCard } from './MemberCard'
import { TagsCard } from './TagsCard'
import { useBots } from './useBots'

export function BotsPage() {
  const { t } = useT()
  const me = useMe()
  const [list, reload] = useBots(me.instance, me.bot_username)
  return (
    <div className="page-stack">
      <PageHead title={t('Bots and tags')} sub={t('The bots that show your buttons, and the tags that group them.')} />
      {list.state === 'loading' && <Skeleton rows={4} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && (
        <>
          {list.data.rows.length === 0 && (
            <Empty title={t('You have no uploader or guardian bot yet')} icon={BotIcon}>
              <p className="muted small">{t('Make one from the main panel, then come back here to connect it.')}</p>
            </Empty>
          )}
          {list.data.rows.length > 0 && (
            <div className="pr-grid">
              {list.data.rows.map((r) => (
                <BotCard key={r.key} row={r} mine={list.data.mine} tags={list.data.tags} onChanged={reload} />
              ))}
            </div>
          )}
          <div className="pr-grid wide">
            <TagsCard tags={list.data.tags} rows={list.data.rows} onChanged={reload} />
            <MemberCard members={list.data.members} onChanged={reload} />
          </div>
        </>
      )}
    </div>
  )
}
