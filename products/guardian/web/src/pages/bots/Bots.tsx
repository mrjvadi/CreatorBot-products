import { useEffect, useState } from 'react'
import { AlertTriangle, Bot, CheckCircle2, KeyRound, Link2, Loader2, Plus, RefreshCw, Trash2, XCircle } from 'lucide-react'
import { api, call, hub, type HubBot, type Target } from '../../api'
import { useMe } from '../../App'
import { PageHead } from '@kit/ui'
import { useT } from '@kit/i18n'
import { describe, n, useLoad } from '@kit/lib'
import { MemberBots } from '@kit/memberbot'
import { PromoAds } from '@kit/promo'
import { Confirm, Empty, Field, Notice, Skeleton, Switch, useToast } from '@kit/ui'
import { NotConnectedError, checkAgreement, connectUploader, fixAgreement, guardianName, removeTarget, retryConnect, rotateKey, setMembership, uploaderProblem, type Where } from './connect'

export function BotsPage() {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [list, reload] = useLoad(() => api.targets(), [])
  const [adding, setAdding] = useState(false)
  const [busy, setBusy] = useState<number | null>(null)
  const [removing, setRemoving] = useState<Target | null>(null)
  const [rotating, setRotating] = useState<Target | null>(null)
  const can = me.perms.targets
  // 'mismatch': the uploader and this guardian disagree about where membership is checked.
  const [agree, setAgree] = useState<Record<number, 'ok' | 'mismatch' | 'unknown'>>({})
  const [stuck, setStuck] = useState<Record<number, true>>({})

  useEffect(() => {
    if (list.state !== 'ok') return
    let live = true
    ;(async () => {
      const g = await guardianName().catch(() => '')
      if (!g) return
      const next: Record<number, 'ok' | 'mismatch' | 'unknown'> = {}
      for (const x of list.data) if (x.kind === 'uploader' && x.connected) next[x.id] = await checkAgreement(x, g)
      if (live) setAgree(next)
    })()
    return () => {
      live = false
    }
  }, [list])

  async function chooseWhere(x: Target, to: Where) {
    if (to === x.membership) return
    setBusy(x.id)
    try {
      const r = await setMembership(x, to, await guardianName())
      if ('mismatch' in r) {
        setStuck((s) => ({ ...s, [x.id]: true }))
        toast('error', t('The two bots now disagree. Press “Fix” to make them agree.'))
      } else toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(e instanceof NotConnectedError ? uploaderProblem(e) : describe(e)) + ' ' + t('Nothing was changed.'))
    } finally {
      setBusy(null)
      reload()
    }
  }

  async function fix(x: Target) {
    setBusy(x.id)
    try {
      await fixAgreement(x, await guardianName())
      setStuck((s) => {
        const c = { ...s }
        delete c[x.id]
        return c
      })
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(e instanceof NotConnectedError ? uploaderProblem(e) : describe(e)))
    } finally {
      setBusy(null)
      reload()
    }
  }

  async function run(id: number, op: () => Promise<unknown>, ok: string) {
    setBusy(id)
    try {
      await op()
      toast('ok', t(ok))
    } catch (e) {
      toast('error', t(e instanceof NotConnectedError ? uploaderProblem(e) : describe(e)))
    } finally {
      setBusy(null)
      reload()
    }
  }

  return (
    <>
      <PageHead title={t('Bots')} sub={t('The bots people are sent to after the checks.')}>
        {can && (
          <button type="button" onClick={() => setAdding(true)}>
            <Plus /> {t('Connect a bot')}
          </button>
        )}
      </PageHead>

      {list.state === 'loading' && <Skeleton rows={3} />}
      {list.state === 'error' && <Notice kind="error" retry={reload}>{t(list.error)}</Notice>}
      {list.state === 'ok' && list.data.length === 0 && (
        <Empty title={t('No bot is connected yet.')}>
          <p className="muted small">{t('Connect one of your uploaders: then you can make links for its codes.')}</p>
          {can && (
            <button type="button" onClick={() => setAdding(true)}>
              <Plus /> {t('Connect a bot')}
            </button>
          )}
        </Empty>
      )}
      {list.state === 'ok' && list.data.length > 0 && (
        <div className="bot-grid">
          {list.data.map((x) => (
            <section key={x.id} className="card bot-card">
              <div className="bot-head">
                <span className={'row-ico' + (x.kind === 'uploader' && x.connected && x.enabled ? ' ok' : ' warn')} aria-hidden>
                  <Bot />
                </span>
                <div className="grow">
                  <div className="name">{x.label}</div>
                  <div className="meta">
                    <bdi dir="ltr">@{x.bot_username}</bdi>
                    <span>{t('{n} links', { n: n(x.codes) })}</span>
                  </div>
                </div>
                {can && (
                  <div className="g-act">
                    {x.kind === 'uploader' && x.connected && (
                      <button type="button" className="ghost icon" title={t('New key')} aria-label={t('New key')} disabled={busy === x.id} onClick={() => setRotating(x)}>
                        <KeyRound />
                      </button>
                    )}
                    <button type="button" className="danger icon" title={t('Remove')} aria-label={t('Remove')} disabled={busy === x.id} onClick={() => setRemoving(x)}>
                      <Trash2 />
                    </button>
                  </div>
                )}
              </div>
              <div className="meta" style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 10 }}>
                {x.kind === 'uploader' ? (
                  x.connected ? (
                    <span className="pill ok">
                      <CheckCircle2 /> {t('Connected')}
                    </span>
                  ) : (
                    <span className="pill warn">
                      <AlertTriangle /> {t('Not connected yet')}
                    </span>
                  )
                ) : (
                  <span className="pill warn">
                    <AlertTriangle /> {t('Not protected: people can also enter it directly')}
                  </span>
                )}
                {!x.enabled && <span className="pill off">{t('Off')}</span>}
              </div>
              {can && (
                <div className="rows">
                  <Switch
                    label={t('Active')}
                    hint={t('Turn it off to pause this bot without removing it.')}
                    checked={x.enabled}
                    disabled={busy === x.id}
                    onChange={(v) => run(x.id, () => api.patchTarget(x.id, { enabled: v }), v ? 'Turned on' : 'Turned off')}
                  />
                </div>
              )}
              {can && x.kind === 'uploader' && !x.connected && (
                <div className="btn-row" style={{ marginTop: 10 }}>
                  <button type="button" className="secondary" disabled={busy === x.id} onClick={() => run(x.id, () => retryConnect(x), 'Connected')}>
                    {busy === x.id ? <Loader2 className="spin" /> : <RefreshCw />} {t('Try again')}
                  </button>
                </div>
              )}
              {x.kind === 'uploader' && x.connected && (
                <fieldset className="opt-group" disabled={!can || busy === x.id}>
                  <legend>{t('Where are the channels checked?')}</legend>
                  <div className="opt-cards">
                    {(['guardian', 'uploader'] as Where[]).map((w) => (
                      <label key={w} className="opt">
                        <input type="radio" name={'where-' + x.id} checked={x.membership === w} onChange={() => chooseWhere(x, w)} />
                        <div>
                          <b>{w === 'guardian' ? t('In the guardian') : t('In the uploader')}</b>
                          <span>{w === 'guardian' ? t('The guardian checks the locked channels; the uploader only sends the file.') : t('The uploader checks the locked channels itself; the guardian skips that check.')}</span>
                        </div>
                      </label>
                    ))}
                  </div>
                  {(agree[x.id] === 'mismatch' || stuck[x.id]) && (
                    <Notice kind="warn">
                      {t('The uploader and the guardian disagree about where channels are checked.')}{' '}
                      {can && (
                        <button type="button" className="sm" disabled={busy === x.id} onClick={() => fix(x)}>
                          {t('Fix')}
                        </button>
                      )}
                    </Notice>
                  )}
                </fieldset>
              )}
            </section>
          ))}
        </div>
      )}
      {list.state === 'ok' && list.data.some((x) => x.kind === 'uploader' && !x.connected) && (
        <Notice kind="warn">{t('A bot that is not connected is skipped: people who open its links see “not available”. Press “Try again”.')}</Notice>
      )}

      <MemberBots call={call} canManage={can} />
      <PromoAds call={call} canManage={can} canSetMax={me.perms.texts} />

      {adding && <ConnectDialog existing={list.state === 'ok' ? list.data : []} onClose={() => setAdding(false)} onDone={() => { setAdding(false); reload() }} />}

      <Confirm
        open={removing !== null}
        title={t('Remove {name}', { name: removing?.label ?? '' })}
        body={t('Its links stop working and are deleted. The uploader itself is not touched.')}
        confirmLabel={t('Remove')}
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          const x = removing
          setRemoving(null)
          if (!x) return
          setBusy(x.id)
          removeTarget(x)
            .then((told) => toast(told ? 'ok' : 'error', t(told ? 'Removed' : 'Removed here, but the uploader could not be told. Disconnect the guardian in the uploader too.')))
            .catch((e) => toast('error', t(describe(e))))
            .finally(() => { setBusy(null); reload() })
        }}
      />
      <Confirm
        open={rotating !== null}
        title={t('New key for {name}', { name: rotating?.label ?? '' })}
        body={t('A new key is made and given to the uploader. Links keep working; people who already got a button must press it again.')}
        confirmLabel={t('Make a new key')}
        onClose={() => setRotating(null)}
        onConfirm={() => {
          const x = rotating
          setRotating(null)
          if (x) run(x.id, () => rotateKey(x), 'New key is in place')
        }}
      />
    </>
  )
}

type Step = 'idle' | 'identify' | 'create' | 'send' | 'done' | 'failed'

function ConnectDialog({ existing, onClose, onDone }: { existing: Target[]; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const [mode, setMode] = useState<'uploader' | 'external'>('uploader')
  const [bots] = useLoad(() => hub.bots(), [])
  const [picked, setPicked] = useState('')
  const [label, setLabel] = useState('')
  const [username, setUsername] = useState('')
  const [step, setStep] = useState<Step>('idle')
  const [problem, setProblem] = useState('')
  const [created, setCreated] = useState(false)
  const used = new Set(existing.map((x) => x.uploader_instance))
  const uploaders: HubBot[] = bots.state === 'ok' ? bots.data.filter((b) => b.product === 'uploader' && !used.has(b.instance)) : []
  const running = step === 'identify' || step === 'create' || step === 'send'

  async function go() {
    setProblem('')
    try {
      if (mode === 'uploader') {
        const b = uploaders.find((x) => x.instance === picked)
        setStep('identify')
        await connectUploader(picked, label.trim() || b?.title || t('Uploader'), (s) => { setStep(s); if (s === 'send') setCreated(true) })
      } else {
        setStep('create')
        await api.addExternal({ label: label.trim() || username, bot_username: username })
      }
      setStep('done')
      onDone()
    } catch (e) {
      setStep('failed')
      if (e instanceof NotConnectedError) {
        setProblem(uploaderProblem(e))
        setCreated(true)
      } else setProblem(describe(e))
    }
  }

  const ready = mode === 'uploader' ? !!picked : /^@?[A-Za-z0-9_]{5,32}$/.test(username.trim())
  return (
    <dialog ref={(d) => { if (d && !d.open) d.showModal() }} onClose={() => (created ? onDone() : onClose())}>
      <h2>{t('Connect a bot')}</h2>
      <div className="seg" role="group" aria-label={t('Kind of bot')} style={{ marginBottom: 14 }}>
        <button type="button" aria-pressed={mode === 'uploader'} disabled={running} onClick={() => setMode('uploader')}>
          {t('My uploader')}
        </button>
        <button type="button" aria-pressed={mode === 'external'} disabled={running} onClick={() => setMode('external')}>
          {t('Another bot')}
        </button>
      </div>

      {mode === 'uploader' ? (
        <>
          {bots.state === 'loading' && <Skeleton rows={2} />}
          {bots.state === 'error' && <Notice kind="error">{t(bots.error)}</Notice>}
          {bots.state === 'ok' && uploaders.length === 0 && <p className="muted">{t('You have no other uploader to connect. Make one from the main panel first.')}</p>}
          {uploaders.length > 0 && (
            <div className="pick" style={{ marginBottom: 12 }}>
              {uploaders.map((b) => (
                <label key={b.instance}>
                  <input type="radio" name="up" checked={picked === b.instance} disabled={running} onChange={() => { setPicked(b.instance); setLabel(b.title) }} />
                  <span className="grow">{b.title || t('Uploader')}</span>
                </label>
              ))}
            </div>
          )}
          <p className="muted small">{t('A key is made automatically and given to the uploader. You do not copy anything.')}</p>
        </>
      ) : (
        <>
          <Field label={t('Bot username')} hint={t('Any Telegram bot, even outside this platform.')}>
            <input className="ltr" placeholder="@some_bot" value={username} disabled={running} onChange={(e) => setUsername(e.target.value)} />
          </Field>
          <Notice kind="warn">{t('This bot cannot tell who came through the guardian. People can also open it directly.')}</Notice>
        </>
      )}
      {(mode === 'external' || picked) && (
        <Field label={t('Name')}>
          <input value={label} disabled={running} onChange={(e) => setLabel(e.target.value)} maxLength={64} />
        </Field>
      )}

      {step !== 'idle' && mode === 'uploader' && (
        <ul className="steps" aria-live="polite">
          <StepLine now={step} me="identify" text="Reading the uploader" />
          <StepLine now={step} me="create" text="Making the key" />
          <StepLine now={step} me="send" text="Giving the key to the uploader" />
        </ul>
      )}
      {problem && <Notice kind="error">{t(problem)}</Notice>}
      {step === 'failed' && created && <p className="muted small">{t('The bot was added as “not connected yet”. Close this and press “Try again” on it.')}</p>}

      <div className="actions">
        <button type="button" className="secondary" onClick={() => (created ? onDone() : onClose())}>
          {t('Close')}
        </button>
        {!(step === 'failed' && created) && (
          <button type="button" disabled={!ready || running} onClick={go}>
            {running ? <Loader2 className="spin" /> : <Link2 />} {t('Connect')}
          </button>
        )}
      </div>
    </dialog>
  )
}

const ORDER: Step[] = ['identify', 'create', 'send', 'done']
function StepLine({ now, me, text }: { now: Step; me: Step; text: string }) {
  const { t } = useT()
  const failedAt = now === 'failed'
  const idx = ORDER.indexOf(now)
  const mine = ORDER.indexOf(me)
  const state = now === 'done' || idx > mine ? 'done' : idx === mine ? 'wait' : failedAt && mine === 2 ? 'bad' : 'wait'
  return (
    <li className={state}>
      {state === 'done' ? <CheckCircle2 size={16} /> : state === 'bad' ? <XCircle size={16} /> : idx === mine ? <Loader2 size={16} className="spin" /> : <span style={{ width: 16 }} />}
      {t(text)}
    </li>
  )
}
