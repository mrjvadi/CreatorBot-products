import { Lock } from 'lucide-react'
import { locksApi } from '../../../api/locks'
import { useT } from '@kit/i18n'
import { Link, useLoad } from '@kit/lib'
import type { SlotContribution } from '../../../slots'
import type { CodeSlotContext } from '../slots'

// On a code: the library locks that apply to it too. Read-only; they are
// edited in the lock library.
function LibraryLocks() {
  const { t } = useT()
  const [lib] = useLoad(() => locksApi.list(), [])
  if (lib.state !== 'ok') return null // loading, or no right to see the library
  const live = lib.data.locks.filter((l) => l.active)
  if (live.length === 0) return null
  return (
    <section className="card span-12">
      <h2>
        <Lock /> {t('Library locks')}
      </h2>
      <p className="lead">
        {t('These apply to every code, this one included.')} <Link to="/locks">{t('Open the lock library')}</Link>
      </p>
      <ul className="items">
        {live.map((l) => (
          <li key={l.id}>
            <span style={{ flex: 1, minWidth: 0 }}>
              <bdi>{l.title || l.chat_id || l.url}</bdi>
            </span>
            <span className="pill">{l.kind === 'link' ? t('Link button') : l.mode === 'mandatory' ? t('Mandatory') : t('Optional')}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

const c: SlotContribution<CodeSlotContext> = { slot: 'cards', section: 'access', order: 30, render: () => <LibraryLocks /> }
export default c
