import { ArrowRight, History, ToggleLeft, UserPlus, Users, Activity } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, StatTile } from '@kit/ui'
import { api } from '../../api'

export function OverviewPage() {
  const { t } = useT()
  const [data, reload] = useLoad(api.overview, [])
  return (
    <div className="page-stack">
      <PageHead title={t('Overview')}>
        <a className="ghost sm pb-back" href="/#/admin/platform-bots">
          <ArrowRight className="flip-ltr" aria-hidden /> {t('Platform bots')}
        </a>
      </PageHead>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && (
        <Notice kind="error" retry={reload}>
          {t(data.error)}
        </Notice>
      )}
      {data.state === 'ok' && (
        <>
          {!data.data.active && (
            <Notice kind="warn">
              {t('This bot is stopped. Balances, work under way and results stay open.')} <Link to="/features">{t('Features')}</Link>
            </Notice>
          )}
          <div className="tiles three pb-tiles">
            <StatTile icon={Users} label={t('Users of the bot')} value={n(data.data.counts.users)} tone="blue" to="/users" />
            <StatTile icon={Activity} label={t('Active in 30 days')} value={n(data.data.counts.active_30d)} tone="teal" />
            <StatTile icon={UserPlus} label={t('New in 7 days')} value={n(data.data.counts.new_7d)} tone="violet" />
          </div>
          <div className="card pad-0">
            <Link to="/users" className="list-item">
              <span className="row-ico warn" aria-hidden>
                <History />
              </span>
              <span className="grow">
                <span className="title">{t('Known only from history: {n}', { n: n(data.data.counts.history) })}</span>
                <span className="meta">{t('Not counted above. The bot may not be able to message them.')}</span>
              </span>
            </Link>
            <Link to="/features" className="list-item">
              <span className="row-ico" aria-hidden>
                <ToggleLeft />
              </span>
              <span className="grow">
                <span className="title">{t('Switched off: {n}', { n: n(data.data.switched_off) })}</span>
                <span className="meta">{t('Turn parts of the bot on or off')}</span>
              </span>
            </Link>
          </div>
          <p className="pb-note">{t('Only platform admins can open these for now. Separate admins for each bot come with the admins section.')}</p>
        </>
      )}
    </div>
  )
}
