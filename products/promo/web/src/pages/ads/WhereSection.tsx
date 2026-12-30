import { useMemo } from 'react'
import { Link as LinkIcon } from 'lucide-react'
import { api, type Bot, type Tag, type TargetKind } from '../../api'
import { useT } from '@kit/i18n'
import { Link, n, useLoad } from '@kit/lib'
import { Chip, Notice, Skeleton } from '@kit/ui'
import type { Form } from '../../lib/adForm'
import { FieldError, type SectionProps } from './FieldError'

const KINDS: { key: TargetKind; label: string }[] = [
  { key: 'all', label: 'All bots' },
  { key: 'tags', label: 'Bots with a tag' },
  { key: 'bots', label: 'Chosen bots' },
]

/** How many of the connected bots the choice reaches, counted here the way the server resolves it. */
function reach(f: Form, bots: Bot[]): number {
  if (f.targetKind === 'all') return bots.length
  if (f.targetKind === 'bots') return bots.filter((b) => f.bots.includes(b.address)).length
  return bots.filter((b) => b.tags.some((id) => f.tags.includes(id))).length
}

const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v])

/** Which bots get the button: all, those with a tag, or chosen ones. */
export function WhereSection({ f, set, errors, canBots }: SectionProps<Form> & { canBots: boolean }) {
  const { t } = useT()
  const [data, reload] = useLoad(() => (canBots ? Promise.all([api.bots(), api.tags()]) : Promise.resolve(null)), [canBots])
  const loaded = data.state === 'ok' ? data.data : null
  const count = useMemo(() => (loaded ? reach(f, loaded[0]) : null), [f, loaded])
  return (
    <section className="card" aria-labelledby="ad-where">
      <div className="card-head">
        <h2 id="ad-where">{t('Which bots')}</h2>
        {count !== null && <span className="pill accent">{t('Reaches {n} bots', { n: n(count) })}</span>}
      </div>
      <div className="seg" role="group" aria-label={t('Which bots')}>
        {KINDS.map((k) => (
          <button key={k.key} type="button" disabled={!canBots && k.key !== 'all'} aria-pressed={f.targetKind === k.key} onClick={() => set({ targetKind: k.key })}>
            {t(k.label)}
          </button>
        ))}
      </div>
      {!canBots && <p className="muted small">{t('Choosing bots or tags needs the “Bots” permission. Ask the owner.')}</p>}
      {data.state === 'loading' && canBots && <Skeleton rows={2} />}
      {data.state === 'error' && <Notice kind="error" retry={reload}>{t(data.error)}</Notice>}
      {loaded && f.targetKind === 'tags' && <Tags tags={loaded[1]} chosen={f.tags} onToggle={(id) => set({ tags: toggle(f.tags, id) })} />}
      {loaded && f.targetKind === 'bots' && <Bots bots={loaded[0]} chosen={f.bots} onToggle={(a) => set({ bots: toggle(f.bots, a) })} />}
      <FieldError text={errors.target} />
    </section>
  )
}

function Tags({ tags, chosen, onToggle }: { tags: Tag[]; chosen: number[]; onToggle: (id: number) => void }) {
  const { t } = useT()
  if (tags.length === 0)
    return (
      <p className="muted small">
        {t('You have no tag yet.')} <Link to="/bots">{t('Make tags and put them on your bots')}</Link>
      </p>
    )
  return (
    <div className="chips" role="group" aria-label={t('Tags')}>
      {tags.map((x) => (
        <Chip key={x.id} pressed={chosen.includes(x.id)} onClick={() => onToggle(x.id)}>
          {x.name}
        </Chip>
      ))}
    </div>
  )
}

function Bots({ bots, chosen, onToggle }: { bots: Bot[]; chosen: string[]; onToggle: (address: string) => void }) {
  const { t } = useT()
  if (bots.length === 0) return <p className="muted small">{t('No bot is connected yet.')}</p>
  return (
    <div className="pick-list">
      {bots.map((b) => (
        <label key={b.address} className={'pick' + (chosen.includes(b.address) ? ' on' : '')}>
          <input type="checkbox" checked={chosen.includes(b.address)} onChange={() => onToggle(b.address)} />
          <LinkIcon aria-hidden />
          <span className="grow">
            <b>{b.label || b.username}</b>
            <small>{b.username && <bdi dir="ltr">@{b.username}</bdi>}</small>
          </span>
        </label>
      ))}
    </div>
  )
}
