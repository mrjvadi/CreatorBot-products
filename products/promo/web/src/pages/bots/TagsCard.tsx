import { useState } from 'react'
import { Loader2, Pencil, Plus, Tag as TagIcon, Trash2 } from 'lucide-react'
import { api, type Tag } from '../../api'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Confirm, Empty, Notice, Prompt } from '@kit/ui'
import type { BotItem } from './useBots'

type Props = { tags: Tag[]; rows: BotItem[]; onChanged: () => void }

/** Make, rename and delete tags. A tag's name is 1 to 32 characters. */
export function TagsCard({ tags, rows, onChanged }: Props) {
  const { t } = useT()
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [renaming, setRenaming] = useState<Tag | null>(null)
  const [deleting, setDeleting] = useState<Tag | null>(null)
  const uses = (id: number) => rows.filter((r) => r.info?.tags.includes(id)).length

  async function run(op: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await op()
      onChanged()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div>
          <h2>
            <TagIcon aria-hidden /> {t('Tags')}
          </h2>
          <p className="lead">{t('A tag groups bots, so one button can go to all of them: “films”, “music”.')}</p>
        </div>
      </div>
      <form
        className="add-row"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) void run(async () => { await api.createTag(name.trim()); setName('') })
        }}
      >
        <input placeholder={t('New tag name')} aria-label={t('New tag name')} maxLength={32} value={name} disabled={busy} onChange={(e) => setName(e.target.value)} />
        <button type="submit" disabled={busy || !name.trim()}>
          {busy ? <Loader2 className="spin" /> : <Plus />} {t('Add')}
        </button>
      </form>
      {error && <Notice kind="error">{t(error)}</Notice>}
      {tags.length === 0 ? (
        <Empty title={t('No tag yet')} icon={TagIcon} />
      ) : (
        <div className="rows">
          {tags.map((x) => (
            <div key={x.id} className="row-item">
              <span className="text">
                <b>{x.name}</b>
                <small className="muted">{t('On {n} bots', { n: n(uses(x.id)) })}</small>
              </span>
              <span className="btn-row">
                <button type="button" className="ghost icon" title={t('Rename')} aria-label={t('Rename')} disabled={busy} onClick={() => setRenaming(x)}>
                  <Pencil />
                </button>
                <button type="button" className="danger icon" title={t('Delete')} aria-label={t('Delete')} disabled={busy} onClick={() => setDeleting(x)}>
                  <Trash2 />
                </button>
              </span>
            </div>
          ))}
        </div>
      )}
      <Prompt
        open={renaming !== null}
        title={t('Rename the tag')}
        label={t('New name')}
        placeholder={renaming?.name}
        confirmLabel={t('Save')}
        onClose={() => setRenaming(null)}
        onConfirm={(v) => {
          const tag = renaming
          setRenaming(null)
          if (tag && v.trim()) void run(() => api.renameTag(tag.id, v.trim()))
        }}
      />
      <Confirm
        open={deleting !== null}
        title={t('Delete the tag “{name}”?', { name: deleting?.name ?? '' })}
        body={t('Buttons aimed at this tag stop reaching those bots within a minute.')}
        confirmLabel={t('Delete')}
        onClose={() => setDeleting(null)}
        onConfirm={() => {
          const tag = deleting
          setDeleting(null)
          if (tag) void run(() => api.deleteTag(tag.id))
        }}
      />
    </section>
  )
}
