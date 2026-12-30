import { useState, type FormEvent } from 'react'
import { Plus, Waypoints } from 'lucide-react'
import type { Code } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Confirm, InstantTag, Notice, Skeleton, Switch } from '@kit/ui'
import { LinkRow } from './LinkRow'
import { useCodeLinks } from './useCodeLinks'
import './links.css'

// The named links of one code: each with its own switch, expiry, limit and
// numbers, and the choice to close the code's own link.
export function LinksCard({ code, canEdit, onChanged }: { code: Code; canEdit: boolean; onChanged: (c: Code) => void }) {
  const { t } = useT()
  const me = useMe()
  const links = useCodeLinks(code.slug)
  const [name, setName] = useState('')
  const [closing, setClosing] = useState(false)

  async function add(e: FormEvent) {
    e.preventDefault()
    if (name.trim() && (await links.create(name.trim()))) setName('')
  }
  async function namedOnly(on: boolean) {
    if (await links.setNamedOnly(on)) onChanged({ ...code, named_links_only: on })
  }

  return (
    <section className="card nl-card">
      <h2>
        <Waypoints /> {t('Named links')} <InstantTag />
      </h2>
      <p className="muted small">{t('Give each channel its own link and see how many people each one brings.')}</p>
      {links.data.state === 'loading' && <Skeleton rows={3} />}
      {links.data.state === 'error' && (
        <Notice kind="error" retry={links.reload}>
          {t(links.data.error)}
        </Notice>
      )}
      {links.data.state === 'ok' && (
        <>
          {links.data.data.links.length === 0 ? (
            <p className="nl-empty muted small">{t('No named links yet.')}</p>
          ) : (
            <ul className="nl-list">
              {links.data.data.links.map((l) => (
                <LinkRow key={l.id} link={l} botUsername={me.bot_username} canEdit={canEdit} busy={links.busy} onPatch={(p) => links.patch(l.id, p)} onRemove={() => links.remove(l.id)} />
              ))}
            </ul>
          )}
          {canEdit && (
            <form className="nl-add" onSubmit={add}>
              <input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} placeholder={t('e.g. First channel')} aria-label={t('Link name')} />
              <button type="submit" disabled={links.busy || !name.trim()}>
                <Plus /> {t('Add named link')}
              </button>
            </form>
          )}
          <Switch
            checked={links.data.data.named_only}
            disabled={!canEdit || links.busy}
            onChange={(v) => (v ? setClosing(true) : namedOnly(false))}
            label={t('Only through named links')}
            hint={t('Closes the code’s own link.')}
          />
          {!links.data.data.named_only && links.data.data.links.length > 0 && (
            <p className="muted small">{t('The code’s own link still works: switching a named link off does not stop someone who has the code’s own link.')}</p>
          )}
        </>
      )}
      <Confirm
        open={closing}
        title={t('Close the code’s own link?')}
        body={t('Links already shared with the code’s own name stop working, and the code is no longer listed in search.')}
        confirmLabel={t('Close it')}
        onConfirm={() => {
          setClosing(false)
          namedOnly(true)
        }}
        onClose={() => setClosing(false)}
      />
    </section>
  )
}
