import { useMemo, useState } from 'react'
import { ChevronLeft, Clapperboard, Film, Folder, FolderPlus, Layers, Plus, Tv } from 'lucide-react'
import { useMe } from '../../App'
import { SharedArchiveSettings } from './SharedArchive'
import { foldersApi } from '../../api/folders'
import { useT } from '@kit/i18n'
import { Link, describe, n, navigate, useLoad } from '@kit/lib'
import { Empty, Notice, PageHead, Skeleton } from '@kit/ui'
import { NameDialog } from '../folders/Dialogs'
import { buildTree, subtree } from '../folders/tree'
import './media.css'

const LIBRARIES = ['فیلم‌ها', 'سریال‌ها'] as const
const mediaLink = (id: string) => '/media/' + encodeURIComponent(id)

export function MediaPage({ folder = '' }: { folder?: string }) {
  const { t } = useT()
  const { owner } = useMe()
  const [tree, reload] = useLoad(foldersApi.tree, [])
  const [codes, retryCodes] = useLoad(() => folder ? foldersApi.codes(folder) : Promise.resolve([]), [folder])
  const [newFolder, setNewFolder] = useState(false)
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState('')
  const data = tree.state === 'ok' ? tree.data : undefined
  const tr = useMemo(() => (data ? buildTree(data.folders) : null), [data])
  const byId = new Map(data?.folders.map((item) => [item.id, item]))
  const current = byId.get(folder)
  const trail = []
  for (let item = current; item; item = byId.get(item.parent_id)) trail.unshift(item)
  const libraries = data?.folders.filter((item) => !item.parent_id && LIBRARIES.some((name) => name === item.title))
  const children = data?.folders.filter((item) => item.parent_id === folder).sort((a, b) => a.sort_order - b.sort_order) ?? []
  const inSeries = trail[0]?.title === LIBRARIES[1]
  const canAddCode = !inSeries || trail.length >= 3
  // codes under a folder, all levels
  const codesIn = (id: string) => (tr ? subtree(tr, id).reduce((sum, x) => sum + (byId.get(x)?.codes ?? 0), 0) : 0)
  const kidsOf = (id: string) => tr?.children.get(id) ?? []
  const grandKids = (id: string) => kidsOf(id).reduce((sum, x) => sum + kidsOf(x).length, 0)

  async function openLibrary(name: string) {
    if (creating) return
    const existing = libraries?.find((item) => item.title === name)
    if (existing) {
      navigate(mediaLink(existing.id))
      return
    }
    setCreating(true)
    setError('')
    try {
      const library = await foldersApi.create(name, '')
      reload()
      navigate(mediaLink(library.id))
    } catch (e) {
      setError(describe(e))
    } finally {
      setCreating(false)
    }
  }

  const parentTrail = trail[trail.length - 2]
  const back = current ? { to: parentTrail ? mediaLink(parentTrail.id) : '/media', label: parentTrail ? parentTrail.title : t('Film and series') } : undefined
  // what the children are called at this depth
  const KidIcon = inSeries ? (trail.length === 1 ? Tv : Layers) : Folder
  const unit = (kind: 'series' | 'seasons' | 'folders' | 'episodes' | 'movies', v: number) => {
    const p = { n: n(v) }
    return kind === 'series' ? t('{n} series', p) : kind === 'seasons' ? t('{n} seasons', p) : kind === 'folders' ? t('{n} folders', p) : kind === 'episodes' ? t('{n} episodes', p) : t('{n} movies', p)
  }
  const kidKind = inSeries ? (trail.length === 1 ? 'series' : 'seasons') : 'folders'
  const grandKind = kidKind === 'series' ? 'seasons' : 'folders'
  const itemKind = inSeries ? 'episodes' : 'movies'
  const sub = current && tr
    ? [children.length ? unit(kidKind, children.length) : '', unit(itemKind, codesIn(current.id))].filter(Boolean).join(' · ')
    : t('Keep movies and series together. Put new episodes in the season they belong to.')

  return (
    <div className="page-stack">
      <PageHead title={current?.title ?? t('Film and series')} sub={sub} back={back}>
        {current && <>
          {trail.length < (data?.max_depth ?? 0) && <button className="secondary" type="button" onClick={() => setNewFolder(true)}>
            <FolderPlus /> {t(trail.length === 1 && inSeries ? 'New series' : trail.length === 2 && inSeries ? 'New season' : 'New subfolder')}
          </button>}
          {canAddCode && <Link className="btn" to={`/codes/new/${encodeURIComponent(current.id)}`}>
            <Plus /> {t(inSeries ? 'Add episode' : 'Add movie')}
          </Link>}
        </>}
      </PageHead>
      {(error || tree.state === 'error') && <Notice kind="error">
        {t(error || (tree.state === 'error' ? tree.error : ''))}
        {tree.state === 'error' && <button type="button" className="ghost" onClick={reload}>{t('Try again')}</button>}
      </Notice>}
      {tree.state === 'loading' && <Skeleton rows={4} />}
      {data && !folder && <div className="grid">
        {LIBRARIES.map((name, i) => {
          const lib = libraries?.find((item) => item.title === name)
          const Icon = i === 0 ? Clapperboard : Tv
          return <section key={name} className="card span-6 md-lib">
            <div className="md-title">
              <span className={'row-ico ' + (i === 0 ? '' : 'teal')} aria-hidden><Icon /></span>
              <div>
                <h2>{name}</h2>
                <p className="muted small">{lib ? (i === 0 ? t('Movies in one place, with or without folders.') : t('Series, then seasons, then episodes.')) : t('Not created yet. Opening it creates the folder.')}</p>
              </div>
            </div>
            {lib && <dl className="md-stats">
              {i === 0 ? <>
                <div><dd>{n(codesIn(lib.id))}</dd><dt>{t('Movies')}</dt></div>
                <div><dd>{n(kidsOf(lib.id).length)}</dd><dt>{t('Folders')}</dt></div>
              </> : <>
                <div><dd>{n(kidsOf(lib.id).length)}</dd><dt>{t('Series')}</dt></div>
                <div><dd>{n(grandKids(lib.id))}</dd><dt>{t('Seasons')}</dt></div>
                <div><dd>{n(codesIn(lib.id))}</dd><dt>{t('Episodes')}</dt></div>
              </>}
            </dl>}
            <div className="btn-row">
              <button type="button" className="secondary" disabled={creating} onClick={() => void openLibrary(name)}>
                <Film /> {t('Open library')}
              </button>
            </div>
          </section>
        })}
      </div>}
      {!folder && owner && <SharedArchiveSettings />}
      {data && folder && !current && <Notice kind="error">{t('could not open folder')}</Notice>}
      {current && (children.length > 0 || (codes.state === 'ok' && codes.data.length > 0)) && <section className="card pad-0">
        {codes.state === 'error' && <Notice kind="error">{t(codes.error)} <button type="button" className="ghost" onClick={retryCodes}>{t('Try again')}</button></Notice>}
        <div className="list">
          {children.map((item) => {
            const subs = kidsOf(item.id).length
            return <Link key={item.id} to={mediaLink(item.id)} className="list-item">
              <span className="row-ico violet" aria-hidden><KidIcon /></span>
              <span className="grow">
                <span className="title">{item.title}</span>
                <span className="meta">
                  {subs > 0 && <span>{unit(grandKind, subs)}</span>}
                  <span>{unit(itemKind, codesIn(item.id))}</span>
                </span>
              </span>
              <ChevronLeft className="chev flip-ltr" aria-hidden />
            </Link>
          })}
          {codes.state === 'ok' && codes.data.map((item) => <Link key={item.slug} to={`/codes/${encodeURIComponent(item.slug)}`} className="list-item">
            <span className="row-ico teal" aria-hidden><Film /></span>
            <span className="grow">
              <span className="title">{item.title}</span>
              <span className="meta"><code className="md-slug">{item.slug}</code><span>{t('{n} files', { n: n(item.items) })}</span></span>
            </span>
            {!item.enabled && <span className="pill off">{t('Disabled')}</span>}
            <ChevronLeft className="chev flip-ltr" aria-hidden />
          </Link>)}
        </div>
        {codes.state === 'loading' && <Skeleton rows={3} />}
      </section>}
      {current && codes.state === 'loading' && children.length === 0 && <Skeleton rows={3} />}
      {current && codes.state === 'ok' && !children.length && !codes.data.length && <Empty title={t('This folder is empty.')} icon={inSeries ? Tv : Clapperboard}>
        <p className="muted small">{canAddCode ? (inSeries ? t('Add the first episode to this season.') : t('Add the first movie here.')) : trail.length === 1 ? t('Create the first series here.') : t('Create the first season here.')}</p>
      </Empty>}
      {current && data && <NameDialog open={newFolder} parent={current.id} parentTitle={current.title} maxTitle={data.max_title}
        onClose={() => setNewFolder(false)} onDone={(item) => { setNewFolder(false); reload(); navigate(mediaLink(item.id)) }} />}
    </div>
  )
}
