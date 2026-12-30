import { useEffect, useMemo, useRef, useState, type DragEvent, type KeyboardEvent, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, ChevronsDownUp, ChevronsUpDown, Folder as FolderIcon, FolderInput, FolderPlus, FolderTree, GripVertical, Inbox, KeyRound, MoreHorizontal, Pencil, Plus, Trash2, type LucideIcon } from 'lucide-react'
import { useMe } from '../../App'
import { foldersApi, type Folder, type FolderCode, type FolderTree as Data } from '../../api/folders'
import { useT } from '@kit/i18n'
import { Link, describe, n, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton, StatTile, useToast } from '@kit/ui'
import { DeleteDialog, MoveCodesDialog, MoveFolderDialog, NameDialog } from './Dialogs'
import { buildTree, type Tree } from './tree'
import './folders.css'

type Dlg =
  | { kind: 'create'; parent: string }
  | { kind: 'rename'; folder: Folder }
  | { kind: 'move'; folder: Folder }
  | { kind: 'delete'; folder: Folder }
  | { kind: 'codes'; slug: string; from: string }
  | null

// The folder tree: create, rename, move, delete (with the child-handling
// mode) and reorder. Every action is also a bot command (/folder). Reordering
// has three ways in: drag the grip, the up/down buttons, or Alt+Arrow on the
// focused folder name.
export function FoldersPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const canEdit = me.perms.codes
  const [load, reload, setData] = useLoad(() => foldersApi.tree(), [])
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [showCodes, setShowCodes] = useState<Set<string>>(new Set())
  const [dlg, setDlg] = useState<Dlg>(null)
  const [announce, setAnnounce] = useState('')
  const [codesVersion, setCodesVersion] = useState(0)
  const seeded = useRef(false)

  const data = load.state === 'ok' ? load.data : null
  const tree = useMemo(() => (data ? buildTree(data.folders) : null), [data])

  // first load: every folder with children starts open
  useEffect(() => {
    if (data && tree && !seeded.current) {
      seeded.current = true
      setOpen(new Set(data.folders.filter((f) => (tree.children.get(f.id) ?? []).length > 0).map((f) => f.id)))
    }
  }, [data, tree])

  function update(f: (d: Data) => Data) {
    if (data) setData(f(data))
  }
  const toggle = (set: Set<string>, id: string) => {
    const next = new Set(set)
    if (!next.delete(id)) next.add(id)
    return next
  }

  async function reorder(parent: string, order: string[], movedId: string) {
    if (!data) return
    const before = data
    const pos = new Map(order.map((id, i) => [id, i]))
    setData({ ...data, folders: data.folders.map((f) => (pos.has(f.id) ? { ...f, sort_order: pos.get(f.id)! } : f)) })
    try {
      await foldersApi.reorder(parent, order)
      setAnnounce(t('{name} is now number {i} of {total}', { name: before.folders.find((f) => f.id === movedId)?.title ?? '', i: n(order.indexOf(movedId) + 1), total: n(order.length) }))
    } catch (e) {
      setData(before)
      toast('error', t(describe(e)))
    }
  }

  const parentTitle = (id: string) => data?.folders.find((f) => f.id === id)?.title ?? ''

  return (
    <div className="page-stack">
      <PageHead title={t('Folders')} sub={t('Group codes into folders. People can browse them with /folders in the bot.')}>
        {canEdit && (
          <button type="button" onClick={() => setDlg({ kind: 'create', parent: '' })} disabled={!data}>
            <FolderPlus /> {t('New folder')}
          </button>
        )}
      </PageHead>

      {load.state === 'loading' && <Skeleton rows={6} />}
      {load.state === 'error' && (
        <Notice kind="error">
          {t(load.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}

      {data && tree && (
        <>
          <div className="tiles three">
            <StatTile icon={FolderTree} label={t('Folders')} value={n(data.folders.length)} />
            <StatTile icon={KeyRound} tone="teal" label={t('Codes in folders')} value={n(data.folders.reduce((s, f) => s + f.codes, 0))} />
            <StatTile icon={Inbox} tone="amber" label={t('Codes in no folder')} value={n(data.root_codes)} />
          </div>

          {data.folders.length === 0 ? (
            <Empty title={t('No folders yet')} icon={FolderTree}>
              <p className="muted small">{t('Make a folder, then move codes into it from here or from a code’s page.')}</p>
              {canEdit && (
                <button type="button" onClick={() => setDlg({ kind: 'create', parent: '' })}>
                  <Plus /> {t('New folder')}
                </button>
              )}
            </Empty>
          ) : (
            <section className="card pad-0 fo-tree" aria-label={t('Folders')}>
              <div className="fo-bar">
                <span className="muted small">{t('Drag the handle or use the menu to reorder')}</span>
                <span className="btn-row">
                  <button type="button" className="ghost sm" onClick={() => setOpen(new Set(data.folders.filter((f) => (tree.children.get(f.id) ?? []).length > 0).map((f) => f.id)))}>
                    <ChevronsUpDown /> {t('Expand all')}
                  </button>
                  <button type="button" className="ghost sm" onClick={() => setOpen(new Set())}>
                    <ChevronsDownUp /> {t('Collapse all')}
                  </button>
                </span>
              </div>
              <ul className="fo-list">
                <Level
                  parent=""
                  tree={tree}
                  data={data}
                  depth={1}
                  canEdit={canEdit}
                  open={open}
                  showCodes={showCodes}
                  codesVersion={codesVersion}
                  onToggle={(id) => setOpen((s) => toggle(s, id))}
                  onToggleCodes={(id) => setShowCodes((s) => toggle(s, id))}
                  onDialog={setDlg}
                  onReorder={reorder}
                />
              </ul>
            </section>
          )}

          <section className="card pad-0 fo-tree" aria-label={t('Codes in no folder')}>
            <ul className="fo-list">
              <li className="fo-item">
                <div className="fo-row">
                  <span className="fo-toggle-spacer" />
                  <button type="button" className="ghost fo-twist" aria-expanded={showCodes.has('')} aria-label={t('Show codes')} onClick={() => setShowCodes((s) => toggle(s, ''))}>
                    {showCodes.has('') ? <ChevronDown /> : <ChevronRight className="flip" />}
                  </button>
                  <span className="fo-name no-folder">
                    <Inbox className="fo-ic" aria-hidden /> {t('No folder')}
                  </span>
                  <span className="pill fo-count">{t('{n} codes', { n: n(data.root_codes) })}</span>
                </div>
                {showCodes.has('') && <CodeList folder="" version={codesVersion} canEdit={canEdit} onMove={(slug) => setDlg({ kind: 'codes', slug, from: '' })} />}
              </li>
            </ul>
          </section>
        </>
      )}

      <div className="sr-only" aria-live="polite">
        {announce}
      </div>

      {data && (
        <>
          <NameDialog
            open={dlg?.kind === 'create' || dlg?.kind === 'rename'}
            folder={dlg?.kind === 'rename' ? dlg.folder : undefined}
            parent={dlg?.kind === 'create' ? dlg.parent : ''}
            parentTitle={dlg?.kind === 'create' ? parentTitle(dlg.parent) : ''}
            maxTitle={data.max_title}
            onClose={() => setDlg(null)}
            onDone={(f) => {
              if (dlg?.kind === 'create') {
                update((d) => ({ ...d, folders: [...d.folders, f] }))
                if (f.parent_id) setOpen((s) => new Set(s).add(f.parent_id))
                toast('ok', t('Folder created'))
              } else {
                update((d) => ({ ...d, folders: d.folders.map((x) => (x.id === f.id ? { ...x, title: f.title } : x)) }))
                toast('ok', t('Saved'))
              }
            }}
          />
          {dlg?.kind === 'move' && (
            <MoveFolderDialog
              open
              folder={dlg.folder}
              data={data}
              onClose={() => setDlg(null)}
              onDone={(f) => {
                update((d) => ({ ...d, folders: d.folders.map((x) => (x.id === f.id ? { ...x, parent_id: f.parent_id, sort_order: f.sort_order } : x)) }))
                if (f.parent_id) setOpen((s) => new Set(s).add(f.parent_id))
                toast('ok', t('Folder moved'))
              }}
            />
          )}
          {dlg?.kind === 'delete' && (
            <DeleteDialog
              open
              folder={dlg.folder}
              data={data}
              onClose={() => setDlg(null)}
              onDone={() => {
                toast('ok', t('Deleted'))
                setCodesVersion((v) => v + 1)
                reload()
              }}
            />
          )}
          {dlg?.kind === 'codes' && (
            <MoveCodesDialog
              open
              slugs={[dlg.slug]}
              current={dlg.from}
              data={data}
              onClose={() => setDlg(null)}
              onDone={() => {
                toast('ok', t('Code moved'))
                setCodesVersion((v) => v + 1)
                reload()
              }}
            />
          )}
        </>
      )}
    </div>
  )
}

// One level of siblings. Rendering is recursive so each folder owns its open
// state through the shared sets.
function Level(props: {
  parent: string
  tree: Tree
  data: Data
  depth: number
  canEdit: boolean
  open: Set<string>
  showCodes: Set<string>
  codesVersion: number
  onToggle: (id: string) => void
  onToggleCodes: (id: string) => void
  onDialog: (d: Dlg) => void
  onReorder: (parent: string, order: string[], movedId: string) => void
}) {
  const { parent, tree } = props
  const ids = tree.children.get(parent) ?? []
  const dragging = useRef<string | null>(null)
  const [over, setOver] = useState('')

  function place(id: string, to: number) {
    const rest = ids.filter((x) => x !== id)
    const order = [...rest.slice(0, to), id, ...rest.slice(to)]
    if (order.join() !== ids.join()) props.onReorder(parent, order, id)
  }
  const onDrop = (target: string) => (e: DragEvent) => {
    e.preventDefault()
    const id = dragging.current
    dragging.current = null
    setOver('')
    if (id && id !== target && ids.includes(id)) place(id, ids.indexOf(target))
  }

  return (
    <>
      {ids.map((id, idx) => (
        <FolderItem
          key={id}
          folder={tree.byId.get(id)!}
          index={idx}
          count={ids.length}
          isOver={over === id}
          {...props}
          onDragStart={() => (dragging.current = id)}
          onDragOver={(e) => {
            if (dragging.current && dragging.current !== id && ids.includes(dragging.current)) {
              e.preventDefault()
              setOver(id)
            }
          }}
          onDragEnd={() => {
            dragging.current = null
            setOver('')
          }}
          onDrop={onDrop(id)}
          onPlace={(to) => place(id, to)}
        />
      ))}
    </>
  )
}

function FolderItem(props: {
  folder: Folder
  index: number
  count: number
  isOver: boolean
  tree: Tree
  data: Data
  depth: number
  canEdit: boolean
  open: Set<string>
  showCodes: Set<string>
  codesVersion: number
  onToggle: (id: string) => void
  onToggleCodes: (id: string) => void
  onDialog: (d: Dlg) => void
  onReorder: (parent: string, order: string[], movedId: string) => void
  onDragStart: () => void
  onDragOver: (e: DragEvent) => void
  onDragEnd: () => void
  onDrop: (e: DragEvent) => void
  onPlace: (to: number) => void
}) {
  const { t } = useT()
  const { folder: f, tree, depth, canEdit, index, count } = props
  const kids = tree.children.get(f.id) ?? []
  const isOpen = props.open.has(f.id)
  const codesOpen = props.showCodes.has(f.id)
  const canNest = depth < props.data.max_depth

  // Alt+Up / Alt+Down on the folder name: the keyboard way to reorder.
  function onKey(e: KeyboardEvent) {
    if (!canEdit || !e.altKey) return
    if (e.key === 'ArrowUp' && index > 0) {
      e.preventDefault()
      props.onPlace(index - 1)
    } else if (e.key === 'ArrowDown' && index < count - 1) {
      e.preventDefault()
      props.onPlace(index + 1)
    }
  }

  return (
    <li className="fo-item" role="none">
      <div className={'fo-row' + (props.isOver ? ' over' : '')} style={{ paddingInlineStart: 8 + (depth - 1) * 20 }} onDragOver={props.onDragOver} onDrop={props.onDrop}>
        <button
          type="button"
          className="ghost fo-twist"
          aria-expanded={kids.length ? isOpen : undefined}
          aria-label={isOpen ? t('Collapse {name}', { name: f.title }) : t('Expand {name}', { name: f.title })}
          disabled={kids.length === 0}
          onClick={() => props.onToggle(f.id)}
        >
          {kids.length === 0 ? <span className="fo-dot" /> : isOpen ? <ChevronDown /> : <ChevronRight className="flip" />}
        </button>
        {canEdit && count > 1 && (
          <span className="fo-grip" draggable onDragStart={props.onDragStart} onDragEnd={props.onDragEnd} title={t('Drag to reorder')} aria-hidden>
            <GripVertical />
          </span>
        )}
        <button type="button" className="fo-name ghost" onKeyDown={onKey} onClick={() => props.onToggleCodes(f.id)} aria-expanded={codesOpen} title={canEdit && count > 1 ? t('Alt + arrow up or down reorders') : undefined}>
          <FolderIcon className="fo-ic" aria-hidden />
          <bdi>{f.title}</bdi>
        </button>
        {kids.length > 0 && <span className="fo-sub muted small">{t('{n} subfolders', { n: n(kids.length) })}</span>}
        <span className={'pill fo-count' + (f.codes ? ' accent' : '')}>{t('{n} codes', { n: n(f.codes) })}</span>
        {canEdit && (
          <span className="fo-acts">
            <button type="button" className="ghost icon fo-inline" aria-label={t('New subfolder in {name}', { name: f.title })} title={canNest ? t('New subfolder') : t('Folders can be at most {n} levels deep.', { n: n(props.data.max_depth) })} disabled={!canNest} onClick={() => props.onDialog({ kind: 'create', parent: f.id })}>
              <FolderPlus />
            </button>
            <button type="button" className="ghost icon fo-inline" aria-label={t('Rename {name}', { name: f.title })} title={t('Rename')} onClick={() => props.onDialog({ kind: 'rename', folder: f })}>
              <Pencil />
            </button>
            <RowMenu label={t('More actions for {name}', { name: f.title })}>
              {(close) => (
                <>
                  <MenuBtn icon={FolderPlus} cls="fo-menu-only" disabled={!canNest} onClick={() => (close(), props.onDialog({ kind: 'create', parent: f.id }))}>{t('New subfolder')}</MenuBtn>
                  <MenuBtn icon={Pencil} cls="fo-menu-only" onClick={() => (close(), props.onDialog({ kind: 'rename', folder: f }))}>{t('Rename')}</MenuBtn>
                  <MenuBtn icon={FolderInput} onClick={() => (close(), props.onDialog({ kind: 'move', folder: f }))}>{t('Move to another folder')}</MenuBtn>
                  <MenuBtn icon={ArrowUp} disabled={index === 0} label={t('Move {name} up', { name: f.title })} onClick={() => (close(), props.onPlace(index - 1))}>{t('Move up')}</MenuBtn>
                  <MenuBtn icon={ArrowDown} disabled={index === count - 1} label={t('Move {name} down', { name: f.title })} onClick={() => (close(), props.onPlace(index + 1))}>{t('Move down')}</MenuBtn>
                  <div className="menu-sep" />
                  <MenuBtn icon={Trash2} danger label={t('Delete {name}', { name: f.title })} onClick={() => (close(), props.onDialog({ kind: 'delete', folder: f }))}>{t('Delete')}</MenuBtn>
                </>
              )}
            </RowMenu>
          </span>
        )}
      </div>
      {codesOpen && <CodeList folder={f.id} version={props.codesVersion} canEdit={canEdit} onMove={(slug) => props.onDialog({ kind: 'codes', slug, from: f.id })} indent={8 + depth * 20} />}
      {isOpen && kids.length > 0 && (
        <ul className="fo-list" role="group">
          <Level
            parent={f.id}
            tree={tree}
            data={props.data}
            depth={depth + 1}
            canEdit={canEdit}
            open={props.open}
            showCodes={props.showCodes}
            codesVersion={props.codesVersion}
            onToggle={props.onToggle}
            onToggleCodes={props.onToggleCodes}
            onDialog={props.onDialog}
            onReorder={props.onReorder}
          />
        </ul>
      )}
    </li>
  )
}

// The codes directly in one folder, loaded when it is opened.
function CodeList({ folder, version, canEdit, onMove, indent = 28 }: { folder: string; version: number; canEdit: boolean; onMove: (slug: string) => void; indent?: number }) {
  const { t } = useT()
  const [codes, reload] = useLoad<FolderCode[]>(() => foldersApi.codes(folder), [folder, version])
  return (
    <div className="fo-codes" style={{ paddingInlineStart: indent + 28 }}>
      {codes.state === 'loading' && <span className="muted small">{t('Loading…')}</span>}
      {codes.state === 'error' && (
        <Notice kind="error">
          {t(codes.error)}{' '}
          <button type="button" className="ghost" onClick={reload}>
            {t('Try again')}
          </button>
        </Notice>
      )}
      {codes.state === 'ok' && codes.data.length === 0 && <span className="muted small">{t('No codes here.')}</span>}
      {codes.state === 'ok' &&
        codes.data.map((c) => (
          <div key={c.slug} className="fo-code">
            <Link to={`/codes/${encodeURIComponent(c.slug)}`}>
              <code>{c.slug}</code>
            </Link>
            <span className="fo-code-title">{c.title}</span>
            {!c.enabled && <span className="pill off">{t('Disabled')}</span>}
            {canEdit && (
              <button type="button" className="ghost" onClick={() => onMove(c.slug)}>
                <FolderInput /> {t('Move')}
              </button>
            )}
          </div>
        ))}
    </div>
  )
}

// A small "…" menu: opens under the button, closes on Escape, outside click or after a choice.
function RowMenu({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    if (!open) return
    const out = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false) }
    const items = () => [...(ref.current?.querySelectorAll<HTMLElement>('[role=menuitem]:not([disabled])') ?? [])]
    items()[0]?.focus()
    const esc = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'Escape') { setOpen(false); ref.current?.querySelector<HTMLElement>('button[aria-haspopup=menu]')?.focus() }
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        const l = items(); if (!l.length) return
        e.preventDefault()
        const i = l.indexOf(document.activeElement as HTMLElement)
        l[(i + (e.key === 'ArrowDown' ? 1 : -1) + l.length) % l.length]!.focus()
      }
    }
    document.addEventListener('mousedown', out)
    document.addEventListener('keydown', esc)
    return () => { document.removeEventListener('mousedown', out); document.removeEventListener('keydown', esc) }
  }, [open])
  return (
    <span className="pop-wrap fo-menu" ref={ref}>
      <button type="button" className="ghost icon" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        <MoreHorizontal />
      </button>
      {open && <div className="pop-panel fo-pop" role="menu">{children(() => setOpen(false))}</div>}
    </span>
  )
}

function MenuBtn({ icon: Icon, children, onClick, danger, disabled, cls = '', label }: { icon: LucideIcon; children: ReactNode; onClick: () => void; danger?: boolean; disabled?: boolean; cls?: string; label?: string }) {
  return (
    <button type="button" role="menuitem" className={'menu-item ' + cls + (danger ? ' danger' : '')} disabled={disabled} aria-label={label} onClick={onClick}>
      <Icon aria-hidden /> {children}
    </button>
  )
}
