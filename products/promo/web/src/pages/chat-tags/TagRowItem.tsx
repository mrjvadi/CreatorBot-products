import { useState } from 'react'
import { Loader2, Pencil, Trash2 } from 'lucide-react'
import { bannerApi, type ChatTag } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Confirm, Notice, Prompt } from '@kit/ui'
import { withDescendants } from '../../lib/tagTree'
import { ParentSelect } from './ParentSelect'

type Props = { tag: ChatTag; depth: number; tags: ChatTag[]; uses: number; onChanged: () => void }

/** One tag in the tree: rename, move under another tag, delete. */
export function TagRowItem({ tag, depth, tags, uses, onChanged }: Props) {
  const { t } = useT()
  const w = useRun()
  const [renaming, setRenaming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const apply = (op: () => Promise<unknown>) => void w.run('w', async () => { await op(); onChanged() })
  return (
    <li className="tag-row">
      <div className="tag-line" style={{ paddingInlineStart: 16 + depth * 20 }}>
        <span className="grow">
          <b>{tag.name}</b>
          <small className="muted">{t('On {n} channels', { n: n(uses) })}</small>
        </span>
        <ParentSelect tags={tags} value={tag.parent_id} exclude={withDescendants(tags, tag.id)} disabled={w.busy !== null} label={t('Parent of {name}', { name: tag.name })} onChange={(id) => apply(() => bannerApi.updateChatTag(tag.id, tag.name, id))} />
        <button type="button" className="ghost icon" disabled={w.busy !== null} title={t('Rename')} aria-label={t('Rename {name}', { name: tag.name })} onClick={() => setRenaming(true)}>
          {w.busy ? <Loader2 className="spin" /> : <Pencil />}
        </button>
        <button type="button" className="danger icon" disabled={w.busy !== null} title={t('Delete')} aria-label={t('Delete {name}', { name: tag.name })} onClick={() => setDeleting(true)}>
          <Trash2 />
        </button>
      </div>
      {w.error && <div className="tag-err"><Notice kind="error">{t(w.error)}</Notice></div>}
      <Prompt
        open={renaming}
        title={t('Rename the tag')}
        label={t('New name')}
        placeholder={tag.name}
        confirmLabel={t('Save')}
        onClose={() => setRenaming(false)}
        onConfirm={(v) => {
          setRenaming(false)
          if (v.trim()) apply(() => bannerApi.updateChatTag(tag.id, v.trim(), tag.parent_id))
        }}
      />
      <Confirm
        open={deleting}
        title={t('Delete the tag “{name}”?', { name: tag.name })}
        body={t('Campaigns aimed at this tag stop reaching its channels. The channels stay.')}
        confirmLabel={t('Delete')}
        onClose={() => setDeleting(false)}
        onConfirm={() => {
          setDeleting(false)
          apply(() => bannerApi.deleteChatTag(tag.id))
        }}
      />
    </li>
  )
}
