import { useState } from 'react'
import { CircleCheck, CirclePause, CirclePlay, FileClock, Loader2, Pause, Pencil, Play, Square, Trash2 } from 'lucide-react'
import { bannerApi, type Campaign, type CampaignAction } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { Link, n, when } from '@kit/lib'
import { Confirm, Notice, useToast } from '@kit/ui'
import { CAMPAIGN_LOOK, endedText } from '../../lib/campaignState'
import { whenText } from '../../lib/schedule'

const ICON = { play: CirclePlay, pause: CirclePause, draft: FileClock, end: CircleCheck }
const DONE: Record<CampaignAction, string> = { pause: 'The campaign is paused', resume: 'The campaign is running', end: 'The campaign has ended' }

type Props = { campaign: Campaign; names: Map<number, string>; onChanged: (c: Campaign | null) => void }

/** One campaign: state, what it sends where and when, and the actions its state allows. */
export function CampaignRow({ campaign: c, names, onChanged }: Props) {
  const { t } = useT()
  const toast = useToast()
  const w = useRun()
  const [asking, setAsking] = useState<'end' | 'delete' | null>(null)
  const look = CAMPAIGN_LOOK[c.state]
  const Icon = ICON[look.icon]
  const off = w.busy !== null
  const act = (a: CampaignAction) => void w.run(a, async () => { const next = await bannerApi.changeCampaign(c.id, c.version, a); toast('ok', `${t(DONE[a])}. ${t('It reaches the sends within a minute.')}`); onChanged(next) })
  const bannerNames = c.banners.map((id) => names.get(id)).filter((x): x is string => x !== undefined)

  return (
    <section className="card ad-row">
      <header className="ad-top">
        <Link to={`/campaigns/${c.id}`} className="title">{c.name}</Link>
        <span className={'pill ' + look.tone}><Icon aria-hidden /> {t(c.state === 'ended' ? endedText(c.ended_reason) : look.label)}</span>
      </header>
      <dl className="ad-facts">
        <div><dt>{t('Banners')}</dt><dd>{bannerNames.length > 0 ? bannerNames.join(t(', ')) : t('None left')}</dd></div>
        <div><dt>{t('Where')}</dt><dd>{t('{a} tags, {b} channels', { a: n(c.tags.length), b: n(c.chats.length) })}{c.min_member_count > 0 && <>{t(', ')}{t('at least {n} members', { n: n(c.min_member_count) })}</>}</dd></div>
        <div><dt>{t('When')}</dt><dd>{whenText(c.windows, t)}{t(', ')}{t('every {n} minutes', { n: n(c.interval_minutes) })}</dd></div>
        {c.end_at > 0 && <div><dt>{t('Ends on')}</dt><dd>{when(new Date(c.end_at).toISOString())}</dd></div>}
      </dl>
      {c.refusal && <Notice kind="warn">{t('This campaign is not being planned: its repeating replies would use more of Telegram’s rate than the bot may spend. Fewer channels or a longer period fixes it.')} <span className="ltr-num">{c.refusal}</span></Notice>}
      {w.error && <Notice kind="error">{t(w.error)}</Notice>}
      <div className="btn-row">
        {(c.state === 'draft' || c.state === 'paused') && (
          <button type="button" className="sm" disabled={off} onClick={() => act('resume')}>{w.busy === 'resume' ? <Loader2 className="spin" /> : <Play />} {t(c.state === 'draft' ? 'Start' : 'Resume')}</button>
        )}
        {c.state === 'running' && (
          <button type="button" className="secondary sm" disabled={off} onClick={() => act('pause')}>{w.busy === 'pause' ? <Loader2 className="spin" /> : <Pause />} {t('Pause')}</button>
        )}
        {c.state !== 'ended' && <Link to={`/campaigns/${c.id}`} className="btn secondary sm"><Pencil aria-hidden /> {t('Edit')}</Link>}
        {c.state !== 'ended' && (
          <button type="button" className="danger sm" disabled={off} onClick={() => setAsking('end')}>{w.busy === 'end' ? <Loader2 className="spin" /> : <Square />} {t('End')}</button>
        )}
        {(c.state === 'ended' || c.state === 'draft') && (
          <button type="button" className="danger icon" disabled={off} title={t('Delete')} aria-label={t('Delete {name}', { name: c.name })} onClick={() => setAsking('delete')}>{w.busy === 'delete' ? <Loader2 className="spin" /> : <Trash2 />}</button>
        )}
      </div>
      {c.state === 'running' && <p className="muted small">{t('Pausing or ending takes effect within a minute.')}</p>}
      <Confirm
        open={asking !== null}
        title={asking === 'end' ? t('End “{name}”?', { name: c.name }) : t('Delete “{name}”?', { name: c.name })}
        body={asking === 'end' ? t('It stops sending within a minute and cannot be started again.') : t('The campaign is removed for good. Its banners and channels stay.')}
        confirmLabel={asking === 'end' ? t('End') : t('Delete')}
        onClose={() => setAsking(null)}
        onConfirm={() => {
          const what = asking
          setAsking(null)
          if (what === 'end') act('end')
          else void w.run('delete', async () => { await bannerApi.deleteCampaign(c.id); toast('ok', t('The campaign was deleted')); onChanged(null) })
        }}
      />
    </section>
  )
}
