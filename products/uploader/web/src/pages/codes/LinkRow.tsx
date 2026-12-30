import { useState } from 'react'
import { Pencil, Trash2 } from 'lucide-react'
import { deepLink } from '../../api/codes'
import type { CodeLink, LinkInput } from '../../api/links'
import { useT } from '@kit/i18n'
import { fromLocalInput, n, toLocalInput, when } from '@kit/lib'
import { Confirm, CopyButton, DateTimeField, Field, Switch } from '@kit/ui'
import { FormDialog } from '../locks/Dialog'

const STATE = { ok: ['ok', 'Active'], off: ['off', 'Off'], expired: ['warn', 'Expired'], full: ['warn', 'Full'] } as const

// One named link: its address, its switch, its real numbers.
export function LinkRow({ link, botUsername, canEdit, busy, onPatch, onRemove }: { link: CodeLink; botUsername: string; canEdit: boolean; busy: boolean; onPatch: (l: LinkInput) => Promise<boolean>; onRemove: () => void }) {
  const { t } = useT()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const url = deepLink(botUsername, link.payload)
  const [tone, label] = STATE[link.state]

  return (
    <li className="nl-row">
      <div className="nl-head">
        <strong className="nl-name">
          <bdi>{link.name}</bdi>
        </strong>
        <span className={'pill ' + tone}>{t(label)}</span>
        {canEdit && <Switch compact checked={link.active} disabled={busy} onChange={(v) => onPatch({ active: v })} ariaLabel={t('Link {name} on', { name: link.name })} />}
      </div>
      <div className="nl-url">
        <code dir="ltr">{url || link.payload}</code>
        <CopyButton text={url || link.payload} label={t('Copy')} />
      </div>
      <dl className="nl-nums">
        <Num label={t('Opened')} value={n(link.opened)} />
        <Num label={t('Received')} value={link.max_people > 0 ? t('{a} of {b}', { a: n(link.received), b: n(link.max_people) }) : n(link.received)} />
        <Num label={t('Downloads')} value={n(link.downloads)} />
      </dl>
      <div className="nl-foot">
        <span className="muted small">{link.expires_at ? t('Ends {when}', { when: when(link.expires_at) }) : t('Never expires')}</span>
        {canEdit && (
          <span className="nl-tools">
            <button type="button" className="ghost icon" disabled={busy} onClick={() => setEditing(true)} aria-label={t('Edit') + ' ' + link.name}>
              <Pencil />
            </button>
            <button type="button" className="ghost icon" disabled={busy} onClick={() => setRemoving(true)} aria-label={t('Delete') + ' ' + link.name}>
              <Trash2 />
            </button>
          </span>
        )}
      </div>
      {editing && <EditLink link={link} busy={busy} onClose={() => setEditing(false)} onSave={async (l) => { if (await onPatch(l)) setEditing(false) }} />}
      <Confirm
        open={removing}
        title={t('Delete this link?')}
        body={t('Its address stops working and its numbers are removed.')}
        confirmLabel={t('Delete')}
        onConfirm={() => {
          setRemoving(false)
          onRemove()
        }}
        onClose={() => setRemoving(false)}
      />
    </li>
  )
}

function Num({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </div>
  )
}

function EditLink({ link, busy, onClose, onSave }: { link: CodeLink; busy: boolean; onClose: () => void; onSave: (l: LinkInput) => void }) {
  const { t } = useT()
  const [name, setName] = useState(link.name)
  const [expires, setExpires] = useState(toLocalInput(link.expires_at))
  const [max, setMax] = useState(link.max_people > 0 ? String(link.max_people) : '')
  const maxN = max.trim() === '' ? 0 : Number(max)
  const ok = name.trim() !== '' && Number.isInteger(maxN) && maxN >= 0
  return (
    <FormDialog open title={t('Edit link')} submitLabel={t('Save')} busy={busy} canSubmit={ok} onClose={onClose} onSubmit={() => onSave({ name: name.trim(), expires_at: fromLocalInput(expires) ?? '', max_people: maxN })}>
      <Field label={t('Link name')} hint={t('Only you see it.')}>
        <input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      </Field>
      <DateTimeField label={t('Stops working on')} value={expires} onChange={setExpires} emptyText={t('Never expires')} />
      <Field label={t('Limit of people')} hint={t('How many people can receive the files through it. Empty: no limit.')}>
        <input type="number" min={0} inputMode="numeric" value={max} onChange={(e) => setMax(e.target.value)} />
      </Field>
    </FormDialog>
  )
}
