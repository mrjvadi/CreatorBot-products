/* Page spec: design-system/bot-platform-console/pages/uploader-uploads.md
 * Three sections, each only for the admin who holds its permission:
 *   queue (codes) · settings (settings) · blocked senders (users).
 * No bulk approve and no select-all, by the owner's decision (D-03b). */
import { useState } from 'react'
import { Inbox, ShieldOff, SlidersHorizontal } from 'lucide-react'
import { useMe } from '../../App'
import { uploadsApi } from '../../api/uploads'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Notice, PageHead, Tabs } from '@kit/ui'
import { Bans } from './Bans'
import { Queue } from './Queue'
import { UploadSettingsCard } from './Settings'
import './uploads.css'

type Tab = 'queue' | 'settings' | 'bans'

export function UploadsPage() {
  const { t } = useT()
  const me = useMe()
  const p = me.perms
  const [bans, reloadBans] = useLoad(() => (p.users ? uploadsApi.bans() : Promise.resolve({ bans: [] })), [p.users])
  const [waiting, setWaiting] = useState(0)
  const all = [
    { key: 'queue' as Tab, label: t('Review queue'), icon: Inbox, count: waiting || undefined, ok: p.codes },
    { key: 'settings' as Tab, label: t('Settings'), icon: SlidersHorizontal, count: undefined, ok: p.settings },
    { key: 'bans' as Tab, label: t('Blocklist'), icon: ShieldOff, count: bans.state === 'ok' && bans.data.bans.length ? bans.data.bans.length : undefined, ok: p.users },
  ]
  const shown = all.filter((x) => x.ok)
  const [tab, setTab] = useState<Tab | null>(null)
  const current = tab ?? shown[0]?.key

  return (
    <div className="page-stack up-page">
      <PageHead title={t('User uploads')} sub={t('Users send files to your bot; nothing is published until an admin has looked at it and approved it.')} />
      {shown.length === 0 && <Notice kind="warn">{t('You do not have permission for this')}</Notice>}
      {shown.length > 1 && current && <Tabs tabs={shown} value={current} onChange={setTab} label={t('User uploads')} />}
      {current === 'queue' && <Queue onWaiting={setWaiting} canSettings={p.settings} openSettings={() => setTab('settings')} />}
      {current === 'settings' && <UploadSettingsCard />}
      {current === 'bans' && <Bans data={bans} reload={reloadBans} />}
    </div>
  )
}
