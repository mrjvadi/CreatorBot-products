import { useEffect, useState } from 'react'
import { RotateCcw, Save } from 'lucide-react'
import { menuApi, type TextItem, type TextsView } from '../../api/discovery'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { Notice, PageHead, Skeleton, Switch, useToast } from '@kit/ui'

// The names of the menu buttons; their words are edited on the other tab.
const BUTTON_NAMES: Record<string, string> = {
  newest: 'Newest files button',
  popular: 'Popular files button',
  top: 'Top rated files button',
  search: 'Search button',
  help: 'Help button',
  support: 'Support button',
  wallet: 'My account button',
  series: 'Series button',
  upload: 'Send a file button',
}

export function Menu() {
  const { t } = useT()
  const [view, reload, setView] = useLoad(() => menuApi.list(), [])
  return (
    <div className="page-stack">
      <PageHead title={t('Menu and features')} sub={t('Which buttons your users see, and the small features under files.')} />
      {view.state === 'loading' && <Skeleton rows={6} />}
      {view.state === 'error' && <Notice kind="error" retry={reload}>{t(view.error)}</Notice>}
      {view.state === 'ok' && <Editor view={view.data} onSaved={setView} />}
    </div>
  )
}

// useDraft holds only what the admin changed: key -> new value.
function useDraft(view: TextsView, onSaved: (v: TextsView) => void) {
  const { t } = useT()
  const toast = useToast()
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => setDraft({}), [view])

  const stored = (i: TextItem) => (i.overridden ? i.override : i.default)
  const current = (i: TextItem) => draft[i.key] ?? stored(i)
  const set = (i: TextItem, v: string) =>
    setDraft(({ [i.key]: _, ...rest }) => (v === stored(i) ? rest : { ...rest, [i.key]: v }))

  async function run(action: () => Promise<TextsView>, done: string) {
    setBusy(true)
    setError('')
    try {
      onSaved(await action())
      toast('ok', t(done))
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  return {
    busy,
    error,
    current,
    set,
    dirty: Object.keys(draft).length > 0,
    discard: () => setDraft({}),
    save: () => run(() => menuApi.save(draft), 'Saved'),
    reset: (i: TextItem) => run(() => menuApi.reset(i.key), 'Back to the default'),
  }
}

type Draft = ReturnType<typeof useDraft>

function Editor({ view, onSaved }: { view: TextsView; onSaved: (v: TextsView) => void }) {
  const { t } = useT()
  const d = useDraft(view, onSaved)
  const by = (g: TextItem['group']) => view.items.filter((i) => i.group === g)
  const toggle = (i: TextItem, label: string) => (
    <Switch key={i.key} checked={d.current(i) === '1'} onChange={(v) => d.set(i, v ? '1' : '0')} label={t(label)} hint={i.hint ? t(i.hint) : undefined} />
  )
  return (
    <>
      <section className="card">
        <h2>{t('Menu keyboard')}</h2>
        <p className="lead">{t('Buttons under the chat box for your users. The three lists show only free codes and are off until you turn them on.')}</p>
        {by('menu').filter((i) => !i.sub).map((i) => toggle(i, i.label))}
        <div className="tx-buttons">{by('menu').filter((i) => i.sub).map((i) => toggle(i, BUTTON_NAMES[i.sub!] ?? i.label))}</div>
      </section>

      <section className="card">
        {by('start').map((i) => (
          <StartButtons key={i.key} item={i} draft={d} />
        ))}
      </section>

      <section className="card">
        <h2>{t('Small features')}</h2>
        <p className="lead">{t('Like and dislike are real votes, one per person. Download counts come from your delivery log. Nothing here is a made-up number.')}</p>
        {by('features').map((i) =>
          i.kind === 'toggle' ? (
            toggle(i, i.label)
          ) : (
            <label key={i.key} className="field">
              <span className="field-label">{t(i.label)}</span>
              <input className="ltr tx-number" inputMode="numeric" value={d.current(i)} onChange={(e) => d.set(i, e.target.value)} />
              <span className="hint">{t(i.hint ?? '')}</span>
            </label>
          ),
        )}
      </section>

      {d.error && <Notice kind="error">{t(d.error)}</Notice>}
      {d.dirty && <SaveBar draft={d} />}
    </>
  )
}

function StartButtons({ item, draft }: { item: TextItem; draft: Draft }) {
  const { t } = useT()
  return (
    <div>
      <label className="field">
        <span className="field-label">{t(item.label)}</span>
        <textarea rows={4} dir="auto" value={draft.current(item)} maxLength={item.max} onChange={(e) => draft.set(item, e.target.value)} />
        {item.hint && <span className="hint">{t(item.hint)}</span>}
      </label>
      <div className="btn-row">
        <button type="button" className="ghost sm" disabled={draft.busy || !item.overridden} onClick={() => draft.reset(item)}>
          <RotateCcw /> {t('Reset')}
        </button>
      </div>
    </div>
  )
}

function SaveBar({ draft }: { draft: Draft }) {
  const { t } = useT()
  return (
    <div className="savebar" role="status">
      <span className="savebar-msg">
        <span className="dot" /> {t('Unsaved changes')}
      </span>
      <div className="savebar-actions">
        <button type="button" className="secondary" disabled={draft.busy} onClick={draft.discard}>
          {t('Discard')}
        </button>
        <button type="button" disabled={draft.busy} onClick={draft.save}>
          <Save /> {t('Save changes')}
        </button>
      </div>
    </div>
  )
}
