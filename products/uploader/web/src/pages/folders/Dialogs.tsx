import { useEffect, useRef, useState, type ReactNode } from 'react'
import { foldersApi, type DeleteMode, type Folder, type FolderTree } from '../../api/folders'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Field, Notice } from '@kit/ui'
import { FolderSelect } from './FolderSelect'
import { buildTree, cannotMove, subtree } from './tree'

// A native <dialog> around a form: focus-trapped, closed by Escape, submitted
// by Enter, and it shows its own error next to the buttons.
function FormDialog({
  open,
  title,
  submitLabel,
  danger,
  busy,
  canSubmit = true,
  error,
  onSubmit,
  onClose,
  children,
}: {
  open: boolean
  title: string
  submitLabel: string
  danger?: boolean
  busy?: boolean
  canSubmit?: boolean
  error?: string
  onSubmit: () => void
  onClose: () => void
  children: ReactNode
}) {
  const { t } = useT()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog ref={ref} className="fo-dialog" onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (canSubmit && !busy) onSubmit()
        }}
      >
        <h2>{title}</h2>
        {children}
        {error && <Notice kind="error">{t(error)}</Notice>}
        <div className="actions">
          <button type="button" className="secondary" onClick={onClose}>
            {t('Cancel')}
          </button>
          <button type="submit" className={danger ? 'danger solid' : ''} disabled={!canSubmit || busy}>
            {busy ? t('Saving…') : submitLabel}
          </button>
        </div>
      </form>
    </dialog>
  )
}

/** Create (folder undefined) or rename. parent is where a new folder goes. */
export function NameDialog({
  open,
  folder,
  parent,
  parentTitle,
  maxTitle,
  onDone,
  onClose,
}: {
  open: boolean
  folder?: Folder
  parent: string
  parentTitle: string
  maxTitle: number
  onDone: (f: Folder) => void
  onClose: () => void
}) {
  const { t } = useT()
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (open) {
      setTitle(folder?.title ?? '')
      setError('')
      setBusy(false)
    }
  }, [open, folder])
  async function submit() {
    setBusy(true)
    setError('')
    try {
      onDone(folder ? await foldersApi.rename(folder.id, title) : await foldersApi.create(title, parent))
      onClose()
    } catch (e) {
      setError(describe(e))
      setBusy(false)
    }
  }
  return (
    <FormDialog
      open={open}
      title={folder ? t('Rename folder') : parent ? t('New subfolder') : t('New folder')}
      submitLabel={folder ? t('Save') : t('Create folder')}
      busy={busy}
      error={error}
      canSubmit={title.trim() !== '' && title.trim() !== folder?.title}
      onSubmit={submit}
      onClose={onClose}
    >
      {!folder && <p className="muted small">{parent ? t('Inside {name}', { name: parentTitle }) : t('At the top level')}</p>}
      <Field label={t('Folder name')} hint={t('Up to {n} characters.', { n: n(maxTitle) })}>
        <input value={title} maxLength={maxTitle} autoFocus onChange={(e) => setTitle(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

/** Move a folder under another (or to the top). */
export function MoveFolderDialog({ open, folder, data, onDone, onClose }: { open: boolean; folder: Folder; data: FolderTree; onDone: (f: Folder) => void; onClose: () => void }) {
  const { t } = useT()
  const [dest, setDest] = useState(folder.parent_id)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (open) {
      setDest(folder.parent_id)
      setError('')
      setBusy(false)
    }
  }, [open, folder])
  const tree = buildTree(data.folders)
  const disabled: Record<string, string> = {}
  for (const f of data.folders) {
    const why = cannotMove(tree, folder.id, f.id, data.max_depth)
    if (why === 'self') disabled[f.id] = 'this folder'
    else if (why === 'inside') disabled[f.id] = 'inside it'
    else if (why === 'deep') disabled[f.id] = 'too deep'
  }
  async function submit() {
    setBusy(true)
    setError('')
    try {
      onDone(await foldersApi.move(folder.id, dest))
      onClose()
    } catch (e) {
      setError(describe(e))
      setBusy(false)
    }
  }
  return (
    <FormDialog open={open} title={t('Move “{name}”', { name: folder.title })} submitLabel={t('Move')} busy={busy} error={error} canSubmit={dest !== folder.parent_id} onSubmit={submit} onClose={onClose}>
      <FolderSelect folders={data.folders} value={dest} onChange={setDest} disabled={disabled} rootLabel={t('Top level')} label={t('Move into')} />
      <p className="muted small">{t('Folders can be at most {n} levels deep.', { n: n(data.max_depth) })}</p>
    </FormDialog>
  )
}

/** Delete with the child-handling mode. Codes are never deleted. */
export function DeleteDialog({ open, folder, data, onDone, onClose }: { open: boolean; folder: Folder; data: FolderTree; onDone: (mode: DeleteMode, r: { removed_folders: number; moved_codes: number }) => void; onClose: () => void }) {
  const { t } = useT()
  const tree = buildTree(data.folders)
  const ids = subtree(tree, folder.id)
  const subs = ids.length - 1
  const codes = ids.reduce((s, id) => s + (tree.byId.get(id)?.codes ?? 0), 0)
  const empty = subs === 0 && folder.codes === 0
  const [mode, setMode] = useState<DeleteMode>('parent')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (open) {
      setMode('parent')
      setError('')
      setBusy(false)
    }
  }, [open])
  async function submit() {
    setBusy(true)
    setError('')
    try {
      onDone(mode, await foldersApi.remove(folder.id, empty ? 'forbid' : mode))
      onClose()
    } catch (e) {
      setError(describe(e))
      setBusy(false)
    }
  }
  const destination = folder.parent_id ? t('the folder above') : t('the top level')
  return (
    <FormDialog open={open} title={t('Delete “{name}”?', { name: folder.title })} submitLabel={t('Delete folder')} danger busy={busy} error={error} onSubmit={submit} onClose={onClose}>
      {empty ? (
        <p className="muted">{t('This folder is empty.')}</p>
      ) : (
        <>
          <p className="muted">{t('It holds {subs} subfolders and {codes} codes. Codes are never deleted: they move to {where}.', { subs: n(subs), codes: n(codes), where: destination })}</p>
          <fieldset className="fo-modes">
            <legend>{t('What happens to what is inside')}</legend>
            <label className="fo-mode">
              <input type="radio" name="mode" checked={mode === 'parent'} onChange={() => setMode('parent')} />
              <span>
                <strong>{t('Move the contents up one level')}</strong>
                <span className="hint">{t('Subfolders and codes move to {where}; only this folder is deleted.', { where: destination })}</span>
              </span>
            </label>
            {subs > 0 && (
              <label className="fo-mode">
                <input type="radio" name="mode" checked={mode === 'cascade'} onChange={() => setMode('cascade')} />
                <span>
                  <strong>{t('Delete the subfolders too')}</strong>
                  <span className="hint">{t('All {n} folders under it are deleted; their codes move to {where}.', { n: n(subs), where: destination })}</span>
                </span>
              </label>
            )}
          </fieldset>
        </>
      )}
    </FormDialog>
  )
}

/** Put codes in a folder. */
export function MoveCodesDialog({ open, slugs, current, data, onDone, onClose }: { open: boolean; slugs: string[]; current: string; data: FolderTree; onDone: (dest: string) => void; onClose: () => void }) {
  const { t } = useT()
  const [dest, setDest] = useState(current)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (open) {
      setDest(current)
      setError('')
      setBusy(false)
    }
  }, [open, current])
  async function submit() {
    setBusy(true)
    setError('')
    try {
      await foldersApi.moveCodes(slugs, dest)
      onDone(dest)
      onClose()
    } catch (e) {
      setError(describe(e))
      setBusy(false)
    }
  }
  return (
    <FormDialog open={open} title={t('Move {n} code(s)', { n: n(slugs.length) })} submitLabel={t('Move')} busy={busy} error={error} canSubmit={dest !== current} onSubmit={submit} onClose={onClose}>
      <p className="muted small">
        <bdi dir="ltr">{slugs.slice(0, 3).join(', ')}</bdi>
        {slugs.length > 3 ? ` +${n(slugs.length - 3)}` : ''}
      </p>
      <FolderSelect folders={data.folders} value={dest} onChange={setDest} rootLabel={t('No folder')} label={t('Move into')} />
    </FormDialog>
  )
}
