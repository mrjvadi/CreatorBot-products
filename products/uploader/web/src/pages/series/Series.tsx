import { useState } from 'react'
import { Film, ImagePlus, Plus, Trash2 } from 'lucide-react'
import { seriesApi, type Series, type SeriesIn } from '../../api/series'
import { foldersApi } from '../../api/folders'
import type { Currency } from '../../api/payments'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { Link, describe, n, navigate, useLoad } from '@kit/lib'
import { Confirm, Empty, Field, Notice, PageHead, Skeleton, StatTile, Switch, useToast } from '@kit/ui'
import { FolderSelect } from '../folders/FolderSelect'
import { amountText, currencyLabel } from '../payments/format'
import './series.css'

const CURRENCIES: Currency[] = ['IRT', 'TON', 'TRON', 'XTR']

// priceLine is what the series charges, or that it is free.
function priceLine(s: Series, t: (k: string) => string, cur: string) {
  if (s.free) return t('Free')
  const parts: string[] = []
  if (s.price_series) parts.push(`${t('Whole series')} ${amountText(s.price_series)}`)
  if (s.price_episode) parts.push(`${t('Per episode')} ${amountText(s.price_episode)}`)
  return parts.join(' · ') + ' ' + cur
}

export function SeriesListPage() {
  const { t } = useT()
  const me = useMe()
  const [data, reload] = useLoad(() => seriesApi.list(), [])
  const [creating, setCreating] = useState(false)
  const canEdit = me.perms.codes
  return (
    <div className="page-stack">
      <PageHead title={t('Series')} sub={t('Sell a folder of episodes as a set: the whole series with its future episodes, or one episode at a time.')}>
        {canEdit && (
          <button type="button" onClick={() => setCreating(true)}>
            <Plus /> {t('New series')}
          </button>
        )}
      </PageHead>
      {creating && <SeriesForm onDone={(id) => { setCreating(false); if (id) navigate(`/series/${id}`); else reload() }} />}
      {data.state === 'loading' && <Skeleton rows={3} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {data.state === 'ok' && data.data.series.length === 0 && !creating && (
        <Empty title={t('No series yet')} icon={Film}>
          <p className="muted small">{t('Pick a folder that holds your episodes, set the prices, and the bot lists it under «Series».')}</p>
        </Empty>
      )}
      {data.state === 'ok' && data.data.series.length > 0 && (
        <div className="series-grid">
          {data.data.series.map((s) => (
            <Link key={s.id} to={`/series/${s.id}`} className="card series-card">
              <div className="series-card-head">
                <span className="row-ico teal" aria-hidden>
                  <Film />
                </span>
                <strong className="grow">
                  <bdi>{s.title}</bdi>
                </strong>
                <span className={'pill ' + (s.visible ? 'ok' : 'off')}>{s.visible ? t('Visible') : t('Hidden')}</span>
              </div>
              <div className="muted small">{priceLine(s, t, currencyLabel(s.currency, t))}</div>
              <div className="series-stats">
                <span>{t('{n} episodes', { n: n(s.episodes) })}</span>
                <span>{t('{n} full buyers', { n: n(s.whole_buyers) })}</span>
                <span>{t('{n} episode sales', { n: n(s.episode_sales) })}</span>
              </div>
            </Link>
          ))}
        </div>
      )}
    </div>
  )
}

// SeriesForm creates a series (a folder is chosen) or edits one (it is not).
// Both prices are optional: leave a price empty to not sell that way, and
// both empty makes the series free.
function SeriesForm({ series, onDone }: { series?: Series; onDone: (createdId?: number) => void }) {
  const { t } = useT()
  const toast = useToast()
  const [folders] = useLoad(async () => (series ? { folders: [] } : await foldersApi.tree()), [])
  const [f, setF] = useState<SeriesIn>({
    folder_id: series?.folder_id ?? '',
    title: series?.title ?? '',
    description: series?.description ?? '',
    currency: series?.currency ?? 'IRT',
    price_series: series?.price_series ?? '',
    price_episode: series?.price_episode ?? '',
    sort_order: series?.sort_order ?? 0,
    visible: series?.visible ?? true,
  })
  const [wholeOn, setWholeOn] = useState(series ? !!series.price_series : true)
  const [epOn, setEpOn] = useState(series ? !!series.price_episode : true)
  const [busy, setBusy] = useState(false)
  const free = !(wholeOn && f.price_series.trim()) && !(epOn && f.price_episode.trim())

  async function save() {
    setBusy(true)
    const body: SeriesIn = { ...f, price_series: wholeOn ? f.price_series.trim() : '', price_episode: epOn ? f.price_episode.trim() : '' }
    try {
      if (series) {
        await seriesApi.update(series.id, body)
        toast('ok', t('Saved'))
        onDone()
      } else {
        const r = await seriesApi.create(body)
        toast('ok', t('Series created'))
        onDone(r.id)
      }
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }
  const set = (patch: Partial<SeriesIn>) => setF({ ...f, ...patch })
  return (
    <section className="card series-form">
      {!series && folders.state === 'ok' && (
        <FolderSelect folders={folders.data.folders} value={f.folder_id ?? ''} onChange={(id) => set({ folder_id: id })} rootLabel={t('Choose the series folder')} label={t('Folder of the series')} />
      )}
      <div className="series-fields">
        <Field label={t('Title')}>
          <input value={f.title} maxLength={120} onChange={(e) => set({ title: e.target.value })} />
        </Field>
        <Field label={t('Currency')}>
          <select value={f.currency} onChange={(e) => set({ currency: e.target.value as Currency })}>
            {CURRENCIES.map((c) => (
              <option key={c} value={c}>{currencyLabel(c, t)}</option>
            ))}
          </select>
        </Field>
      </div>
      <Field label={t('Description')} hint={t('Shown on the series page in the bot.')}>
        <textarea rows={3} maxLength={1000} value={f.description} onChange={(e) => set({ description: e.target.value })} />
      </Field>
      <div className="series-prices">
        <div className="series-price">
          <Switch checked={wholeOn} onChange={setWholeOn} label={t('Sell the whole series')} hint={t('Includes every episode added later.')} />
          {wholeOn && <input aria-label={t('Price of the whole series')} dir="ltr" inputMode="decimal" value={f.price_series} onChange={(e) => set({ price_series: e.target.value })} />}
        </div>
        <div className="series-price">
          <Switch checked={epOn} onChange={setEpOn} label={t('Sell each episode')} />
          {epOn && <input aria-label={t('Price of one episode')} dir="ltr" inputMode="decimal" value={f.price_episode} onChange={(e) => set({ price_episode: e.target.value })} />}
        </div>
      </div>
      {free && <Notice kind="info">{t('No price is set, so this series is free.')}</Notice>}
      <Switch checked={f.visible} onChange={(v) => set({ visible: v })} label={t('Show in the bot')} />
      <div className="btn-row">
        <button type="button" className="secondary" onClick={() => onDone()}>
          {t('Cancel')}
        </button>
        <button type="button" disabled={busy || !f.title.trim() || (!series && !f.folder_id)} onClick={save}>
          {t('Save')}
        </button>
      </div>
    </section>
  )
}

export function SeriesPage({ id }: { id: number }) {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [data, reload] = useLoad(() => seriesApi.get(id), [id])
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const canEdit = me.perms.codes
  const head = <PageHead title={data.state === 'ok' ? data.data.title : t('Series')} back={{ to: '/series', label: t('Series') }} />
  if (data.state === 'loading') return <div className="page-stack">{head}<Skeleton rows={4} /></div>
  if (data.state === 'error') return <div className="page-stack">{head}<Notice kind="error" retry={reload}>{t(data.error)}</Notice></div>
  const s = data.data
  const cur = currencyLabel(s.currency, t)

  async function run(op: () => Promise<unknown>, ok: string) {
    try {
      await op()
      toast('ok', ok)
      reload()
    } catch (e) {
      toast('error', t(describe(e)))
    }
  }
  async function move(i: number, to: number) {
    const ids = s.episode_list.map((e) => e.code_id)
    const [x] = ids.splice(i, 1)
    ids.splice(to, 0, x!)
    await run(() => seriesApi.order(id, ids), t('Order saved'))
  }

  return (
    <div className="page-stack">
      {head}
      <div className="series-tiles">
        <StatTile label={t('Episodes')} value={n(s.episodes)} icon={Film} />
        <StatTile label={t('Full buyers')} value={n(s.whole_buyers)} tone="teal" />
        <StatTile label={t('Episode sales')} value={n(s.episode_sales)} tone="violet" />
        <StatTile label={t('Revenue')} value={`${amountText(s.revenue)} ${cur}`} tone="amber" />
      </div>

      {editing ? (
        <SeriesForm series={s} onDone={() => { setEditing(false); reload() }} />
      ) : (
        <section className="card series-summary">
          <div className="series-sum-main">
            <div className="muted small">{priceLine(s, t, cur)}</div>
            {s.description && <p>{s.description}</p>}
            <span className={'pill ' + (s.visible ? 'ok' : 'off')}>{s.visible ? t('Visible') : t('Hidden')}</span>
          </div>
          {canEdit && (
            <div className="btn-row">
              <button type="button" className="secondary" onClick={() => setEditing(true)}>{t('Edit')}</button>
              <button type="button" className="secondary" onClick={() => run(() => seriesApi.askCover(id), t('Now send the cover photo to the bot.'))}>
                <ImagePlus /> {s.has_cover ? t('Change cover') : t('Set cover')}
              </button>
              {s.has_cover && (
                <button type="button" className="ghost" onClick={() => run(() => seriesApi.clearCover(id), t('Cover removed'))}>{t('Remove cover')}</button>
              )}
              <button type="button" className="danger" onClick={() => setRemoving(true)}>
                <Trash2 /> {t('Delete')}
              </button>
            </div>
          )}
        </section>
      )}

      <section className="card pad-0">
        <div className="series-ep-head">
          <h2>{t('Episodes')}</h2>
          {canEdit && (
            <Link to={`/codes/new/${encodeURIComponent(s.folder_id)}`} className="btn secondary sm">
              <Plus /> {t('Add episode')}
            </Link>
          )}
        </div>
        {s.episode_list.length === 0 ? (
          <p className="muted small series-empty">{t('No episodes yet. Add a code inside the series folder or one of its seasons.')}</p>
        ) : (
          <ul className="ledger">
            {s.episode_list.map((e, i) => (
              <li key={e.code_id} className="ledger-row series-ep">
                <span className="idx num muted">{n(i + 1)}</span>
                <div className="grow">
                  <Link to={`/codes/${encodeURIComponent(e.slug)}`}><bdi>{e.title}</bdi></Link>
                  <div className="pay-meta">
                    <span><bdi>{e.folder_title}</bdi></span>
                    <code>{e.slug}</code>
                    <span>{t('{n} files', { n: n(e.items) })}</span>
                  </div>
                </div>
                {canEdit && (
                  <span className="row">
                    <button type="button" className="ghost icon" disabled={i === 0} aria-label={t('Move up')} onClick={() => move(i, i - 1)}>↑</button>
                    <button type="button" className="ghost icon" disabled={i === s.episode_list.length - 1} aria-label={t('Move down')} onClick={() => move(i, i + 1)}>↓</button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <Confirm
        open={removing}
        title={t('Delete this series?')}
        body={t('The folder and its episodes stay. A series that has buyers cannot be deleted; hide it instead.')}
        confirmLabel={t('Delete')}
        onConfirm={async () => {
          setRemoving(false)
          try {
            await seriesApi.remove(id)
            navigate('/series')
          } catch (e) {
            toast('error', t(describe(e)))
          }
        }}
        onClose={() => setRemoving(false)}
      />
    </div>
  )
}
