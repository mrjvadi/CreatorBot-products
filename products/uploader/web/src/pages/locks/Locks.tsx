import { useState } from 'react'
import { Bell, Lock, Megaphone, Plus, UserPlus } from 'lucide-react'
import { call } from '../../api/core'
import { locksApi, type Library, type LibLock } from '../../api/locks'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { MemberBots } from '@kit/memberbot'
import { Empty, Notice, PageHead, Skeleton, StatTile, Switch, useToast } from '@kit/ui'
import { AddLock } from './AddLock'
import { LockCard } from './LockCard'
import './locks.css'

// The lock library: channels, groups and links every code asks for, on top of
// the locks a single code carries. Every action here is also a bot command
// (/gl); the page is the same library seen from the panel.
export function LocksPage() {
  const { t } = useT()
  const toast = useToast()
  const me = useMe()
  const [lib, reload, setLib] = useLoad(() => locksApi.list(), [])
  const [adding, setAdding] = useState(false)

  function update(f: (d: Library) => Library) {
    if (lib.state === 'ok') setLib(f(lib.data))
  }
  const replace = (l: LibLock) => update((d) => ({ ...d, locks: d.locks.map((x) => (x.id === l.id ? { ...x, ...l, stats: l.stats ?? x.stats } : x)) }))

  async function setNotice(v: boolean) {
    update((d) => ({ ...d, leave_notice: v }))
    try {
      await locksApi.setLeaveNotice(v)
      toast('ok', t('Saved'))
    } catch (e) {
      update((d) => ({ ...d, leave_notice: !v }))
      toast('error', t(describe(e)))
    }
  }

  const data = lib.state === 'ok' ? lib.data : null
  const mandatory = data?.locks.filter((l) => l.kind === 'chat' && l.mode === 'mandatory' && l.active).length ?? 0
  const optional = data?.locks.filter((l) => l.active && (l.kind === 'link' || l.mode === 'optional')).length ?? 0
  const joins = data?.locks.reduce((s, l) => s + l.joins, 0) ?? 0

  return (
    <div className="page-stack">
      <PageHead title={t('Lock library')} sub={t('Channels, groups and links that every code asks for. A code can also carry locks of its own.')}>
        {!adding && (
          <button type="button" onClick={() => setAdding(true)} disabled={!data}>
            <Plus /> {t('Add a lock')}
          </button>
        )}
      </PageHead>

      {adding && data && <AddLock canCheck={data.can_check} maxTitle={data.max_title} onAdded={(l) => update((d) => ({ ...d, locks: [...d.locks, l] }))} onClose={() => setAdding(false)} />}

      {lib.state === 'loading' && <Skeleton rows={5} />}
      {lib.state === 'error' && (
        <Notice kind="error">
          {t(lib.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}

      {data && (
        <>
          <div className="tiles three">
            <StatTile icon={Lock} label={t('Mandatory now')} value={n(mandatory)} note={t('block a file until joined')} />
            <StatTile icon={Megaphone} tone="violet" label={t('Optional now')} value={n(optional)} note={t('shown, never block')} />
            <StatTile icon={UserPlus} tone="teal" label={t('New members')} value={n(joins)} note={t('through library locks')} />
          </div>

          {data.locks.length === 0 && (
            <Empty title={t('No locks yet')} icon={Lock}>
              <p className="muted small">{t('Add a channel and every code will ask users to join it first.')}</p>
              {!adding && (
                <button type="button" onClick={() => setAdding(true)}>
                  <Plus /> {t('Add a lock')}
                </button>
              )}
            </Empty>
          )}

          <div className="lk-list">
            {data.locks.map((l) => (
              <LockCard key={l.id} lock={l} maxTitle={data.max_title} onChanged={replace} onRemoved={(id) => update((d) => ({ ...d, locks: d.locks.filter((x) => x.id !== id) }))} />
            ))}
          </div>

          <section className="card">
            <h2>
              <Bell /> {t('When someone leaves')}
            </h2>
            <Switch
              checked={data.leave_notice}
              onChange={setNotice}
              label={t('Tell people who leave a locked channel')}
              hint={t('They get one message with the join button. Needs the bot to be an admin of the channel.')}
            />
          </section>
        </>
      )}

      <MemberBots call={call} canManage={me.perms.settings} />
    </div>
  )
}
