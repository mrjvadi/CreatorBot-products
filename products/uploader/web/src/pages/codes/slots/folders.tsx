import { useState } from 'react'
import { FolderTree } from 'lucide-react'
import { foldersApi } from '../../../api/folders'
import { useT } from '@kit/i18n'
import { Link, describe, useLoad } from '@kit/lib'
import type { SlotContribution } from '../../../slots'
import { InstantTag, Notice, useToast } from '@kit/ui'
import { FolderSelect } from '../../folders/FolderSelect'
import '../../folders/folders.css'
import type { CodeSlotContext } from '../slots'

// On a code: which folder it is in. Changing it saves at once, the same as
// `/folder move <code> <folder>` in the bot.
function FolderField({ ctx }: { ctx: CodeSlotContext }) {
  const { t } = useT()
  const toast = useToast()
  const slug = ctx.code.slug
  const [tree] = useLoad(() => foldersApi.tree(), [])
  const [where, reload, setWhere] = useLoad(() => foldersApi.ofCode(slug), [slug])
  const [busy, setBusy] = useState(false)

  if (tree.state === 'error' || where.state === 'error') {
    // no right to see folders: show nothing; any other failure: say so
    const msg = tree.state === 'error' ? tree.error : where.state === 'error' ? where.error : ''
    if (/permission/i.test(msg)) return null
    return (
      <section className="card span-6 fo-card">
        <h2>
          <FolderTree /> {t('Folder')}
        </h2>
        <Notice kind="error">
          {t(msg)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      </section>
    )
  }
  if (tree.state !== 'ok' || where.state !== 'ok') return null
  if (tree.data.folders.length === 0 && where.data.folder_id === '') {
    return (
      <section className="card span-6 fo-card">
        <h2>
          <FolderTree /> {t('Folder')}
        </h2>
        <p className="muted small">
          {t('No folders yet.')} <Link to="/folders">{t('Open folders')}</Link>
        </p>
      </section>
    )
  }

  async function change(id: string) {
    setBusy(true)
    try {
      await foldersApi.setCodeFolder(slug, id)
      setWhere(await foldersApi.ofCode(slug))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card span-6 fo-card">
      <h2>
        <FolderTree /> {t('Folder')} <InstantTag />
      </h2>
      {where.data.path.length > 0 && (
        <div className="fo-path">
          {where.data.path.map((p, i) => (
            <span key={p.id}>
              {i > 0 && '‹ '}
              <bdi>{p.title}</bdi>
            </span>
          ))}
        </div>
      )}
      <FolderSelect folders={tree.data.folders} value={where.data.folder_id} onChange={change} rootLabel={t('No folder')} label={t('Put this code in')} busy={busy || !ctx.canEdit} />
      <p className="muted small">
        <Link to="/folders">{t('Open folders')}</Link>
      </p>
    </section>
  )
}

const c: SlotContribution<CodeSlotContext> = { slot: 'cards', section: 'general', order: 40, render: (ctx) => <FolderField ctx={ctx} /> }
export default c
