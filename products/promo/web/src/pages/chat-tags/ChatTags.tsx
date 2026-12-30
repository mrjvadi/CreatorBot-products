import { useState } from 'react'
import { Loader2, Plus, Tags } from 'lucide-react'
import { bannerApi, type ChatTag } from '../../bannerApi'
import { useRun } from '../../hooks/useRun'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { treeRows } from '../../lib/tagTree'
import { ParentSelect } from './ParentSelect'
import { TagRowItem } from './TagRowItem'

export const MAX_TAG_NAME = 32

export function ChatTagsPage() {
  const { t } = useT()
  const [data, reload] = useLoad(async () => {
    const [tags, chats] = await Promise.all([bannerApi.chatTags(), bannerApi.chats()])
    return { tags, uses: (id: number) => chats.filter((c) => c.tags.includes(id)).length }
  }, [])
  const add = useRun()
  const [name, setName] = useState('')
  const [parent, setParent] = useState(0)
  const tags: ChatTag[] = data.state === 'ok' ? data.data.tags : []

  const submit = () =>
    void add.run('add', async () => {
      await bannerApi.createChatTag(name.trim(), parent)
      setName('')
      reload()
    })

  return (
    <div className="page-stack">
      <PageHead title={t('Channel tags')} sub={t('Group channels in a tree. A campaign aimed at a tag reaches the channels under it and under its sub-tags.')} />
      <section className="card">
        <form className="add-row tag-add" onSubmit={(e) => { e.preventDefault(); if (name.trim()) submit() }}>
          <input value={name} maxLength={MAX_TAG_NAME} disabled={add.busy !== null} placeholder={t('New tag name')} aria-label={t('New tag name')} onChange={(e) => setName(e.target.value)} />
          <ParentSelect tags={tags} value={parent} exclude={new Set()} disabled={add.busy !== null} label={t('Under which tag')} onChange={setParent} />
          <button type="submit" disabled={add.busy !== null || !name.trim()}>
            {add.busy ? <Loader2 className="spin" /> : <Plus aria-hidden />} {t('Add')}
          </button>
        </form>
        {add.error && <Notice kind="error">{t(add.error)}</Notice>}
      </section>
      {data.state === 'loading' && <Skeleton rows={4} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && tags.length === 0 && <Empty title={t('No channel tag yet')} icon={Tags}><p className="muted small">{t('Make a tag above, then put it on channels from the Channels page.')}</p></Empty>}
      {data.state === 'ok' && tags.length > 0 && (
        <section className="card pad-0">
          <ul className="tag-tree">
            {treeRows(tags).map(({ tag, depth }) => (
              <TagRowItem key={tag.id} tag={tag} depth={depth} tags={tags} uses={data.data.uses(tag.id)} onChanged={reload} />
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
