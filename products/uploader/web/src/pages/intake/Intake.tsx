import { useT } from '@kit/i18n'
import { Notice, PageHead, Skeleton } from '@kit/ui'
import { useMe } from '../../App'
import { GroupingCard } from './GroupingCard'
import { ImportForm } from './ImportForm'
import { JobCard } from './JobCard'
import { useIntake } from './useIntake'
import './intake.css'

export function IntakePage() {
  const { t } = useT()
  const me = useMe()
  const { state, reload, set } = useIntake()
  if (state.state === 'loading') return <Skeleton rows={6} />
  if (state.state === 'error') return <Notice kind="error" retry={reload}>{t(state.error)}</Notice>
  const { job, grouping } = state.data
  return (
    <div className="page-stack">
      <PageHead title={t('Bring in files')} sub={t('Turn channel posts into codes, and group files that arrive together.')} />
      <div className="grid in-grid">
        {me.perms.codes && (
          <div className="span-8 in-col">
            {job && <JobCard job={job} onChanged={reload} />}
            {job?.state !== 'running' && <ImportForm onStarted={(started) => set({ grouping, job: started })} />}
          </div>
        )}
        <div className={me.perms.codes ? 'span-4 in-col' : 'span-12 in-col'}>
          <GroupingCard grouping={grouping} canEdit={me.perms.settings} onSaved={(saved) => set({ job, grouping: saved })} />
        </div>
      </div>
    </div>
  )
}
