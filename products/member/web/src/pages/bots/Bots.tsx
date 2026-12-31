import { Bot } from 'lucide-react'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { BotRow } from './BotRow'
import { useBots } from './useBots'

export function BotsPage() {
  const { t } = useT()
  const me = useMe()
  return (
    <div className="page-stack">
      <PageHead title={t('Connected bots')} sub={t('Your uploader and guardian bots can ask this bot whether a person joined your channels.')} />
      {me.perms.settings ? <BotList /> : <Notice kind="warn">{t('Connecting bots needs the “Settings” permission too. Ask the owner.')}</Notice>}
    </div>
  )
}

function BotList() {
  const { t } = useT()
  const me = useMe()
  const [list, reload] = useBots(me.instance, me.bot_username)
  if (list.state === 'loading') return <Skeleton rows={3} />
  if (list.state === 'error') return <Notice kind="error" retry={reload}>{t(list.error)}</Notice>
  if (list.data.rows.length === 0)
    return (
      <Empty title={t('You have no uploader or guardian bot yet')} icon={Bot}>
        <p className="muted small">{t('Make one from the main panel, then come back here to connect it.')}</p>
      </Empty>
    )
  return (
    <div className="mb-grid">
      {list.data.rows.map((r) => (
        <BotRow key={r.key} row={r} mine={list.data.mine} canEdit onChanged={reload} />
      ))}
    </div>
  )
}
