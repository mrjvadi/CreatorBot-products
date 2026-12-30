import { useEffect, useState } from 'react'
import { BarChart3, CalendarClock, ExternalLink, FileText, KeyRound, Lock, Plus, Send, Settings2, ShieldAlert, Star, Trash2 } from 'lucide-react'
import { api, type Code, type Lock as LockT } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, fromLocalInput, n, navigate, rich, toLocalInput, useLoad, when } from '@kit/lib'
import { call } from '../../api/core'
import { deepLink } from '../../api/codes'
import { MemberChannels } from '@kit/memberbot'
import { Confirm, CopyButton, DateTimeField, Field, Notice, PageHead, Skeleton, Switch, Tabs, useToast } from '@kit/ui'
import { LockNumbers, PlatformSeats } from '../platform/Platform'
import { CodeSlot } from './slots'
import { CodeStats } from './CodeStats'
import { ItemsCard } from './Items'
import { LinkCard } from './LinkCard'
import { SaveBar, useSavable } from './savebar'

export function CodePage({ slug }: { slug: string }) {
  const { t } = useT()
  const [code, reload, setCode] = useLoad(() => api.code(slug), [slug])
  if (code.state === 'loading') return <Skeleton rows={8} />
  if (code.state === 'error') return <Notice kind="error" retry={reload}>{t(code.error)}</Notice>
  return (
    <SaveBar>
      <Editor key={code.data.slug} code={code.data} onSaved={setCode} />
    </SaveBar>
  )
}

type Form = {
  title: string
  enabled: boolean
  limit: number
  autoDelete: number
  expires: string
  locks: LockT[]
  password: string
  removePassword: boolean
}

function fromCode(c: Code): Form {
  return {
    title: c.title,
    enabled: c.enabled,
    limit: c.limit,
    autoDelete: c.auto_delete_seconds ?? (c.auto_delete_minutes ?? 0) * 60,
    expires: toLocalInput(c.expires_at),
    locks: (c.locks ?? []).map((l) => ({ ...l })),
    password: '',
    removePassword: false,
  }
}

type Section = 'general' | 'files' | 'delivery' | 'access' | 'stats'

// The editor is five sections behind a sticky section bar. Two kinds of
// control, and the page says which is which:
//   - fields (title, limits, password, locks, delivery options) are saved
//     together by the save bar, which appears only when something changed;
//   - actions on a list or a single value (files, folder, paywall, cover)
//     apply at once and carry an "Applies at once" tag.
function Editor({ code, onSaved }: { code: Code; onSaved: (c: Code) => void }) {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const canEdit = me.perms.codes
  const [f, setF] = useState<Form>(() => fromCode(code))
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [sec, setSec] = useState<Section>('general')
  const [seen, setSeen] = useState<Set<Section>>(new Set(['general']))
  // Reset the form when the code's own fields change (a save, another admin),
  // but not when only its files did: a file added or reordered while the admin
  // is typing a title must not discard the title.
  const formSig = JSON.stringify(fromCode(code))
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => setF(fromCode(code)), [formSig])

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((s) => ({ ...s, [k]: v }))
  const setLock = (i: number, patch: Partial<LockT>) => setF((s) => ({ ...s, locks: s.locks.map((l, j) => (j === i ? { ...l, ...patch } : l)) }))

  useSavable('code', {
    dirty: canEdit && JSON.stringify(f) !== formSig,
    reset: () => setF(fromCode(code)),
    save: async () => {
      const saved = await api.saveCode(code.slug, {
        title: f.title,
        enabled: f.enabled,
        limit: f.limit,
        auto_delete_seconds: f.autoDelete,
        expires_at: fromLocalInput(f.expires),
        locks: f.locks.map((l) => ({ chat_id: Number(l.chat_id), title: l.title.trim(), url: l.url.trim() })),
        ...(f.removePassword ? { remove_password: true } : f.password ? { password: f.password } : {}),
      })
      onSaved(saved)
      setF(fromCode(saved)) // also clears the password boxes
    },
  })

  async function remove() {
    setConfirm(false)
    setBusy(true)
    try {
      await api.deleteCode(code.slug)
      toast('ok', t('Code {slug} deleted', { slug: code.slug }))
      navigate('/codes')
    } catch (e) {
      toast('error', t(describe(e)))
      setBusy(false)
    }
  }

  const attach = <code>/attach {code.slug}</code>
  const platform = code.platform ?? []
  const slotCtx = { code, canEdit, onChanged: onSaved }
  const showStats = me.perms.stats
  const tabs: { key: Section; label: string; icon: typeof Settings2 }[] = [
    { key: 'general', label: t('General'), icon: Settings2 },
    { key: 'files', label: t('Files'), icon: FileText },
    { key: 'delivery', label: t('Delivery'), icon: Send },
    { key: 'access', label: t('Access'), icon: KeyRound },
    ...(showStats ? [{ key: 'stats' as Section, label: t('Statistics'), icon: BarChart3 }] : []),
  ]
  const go = (s: Section) => {
    setSec(s)
    setSeen((x) => new Set(x).add(s))
  }
  const expired = !!code.expires_at && new Date(code.expires_at).getTime() < Date.now()
  const link = code.named_links_only ? '' : deepLink(me.bot_username, code.slug)

  return (
    <div className="code-page page-stack">
      <PageHead
        back={{ to: '/codes', label: t('Codes') }}
        title={code.title}
        sub={
          <span className="code-meta">
            {code.title !== code.slug && <code className="slug-chip">{code.slug}</code>}
            {!code.enabled ? <span className="pill off">{t('Disabled')}</span> : expired ? <span className="pill warn">{t('Expired')}</span> : <span className="pill ok">{t('Active')}</span>}
            {code.has_password && (
              <span className="pill">
                <KeyRound /> {t('Password')}
              </span>
            )}
            {code.entitlement && <span className="pill">{t('Paid access')}</span>}
            {code.expires_at && !expired && (
              <span className="pill">
                <CalendarClock /> {t('Ends')} {when(code.expires_at)}
              </span>
            )}
            <span className="muted">{t('{n} files · last change {when}', { n: n(code.items), when: when(code.updated_at) })}</span>
          </span>
        }
      >
        {link && <CopyButton text={link} label={t('Copy link')} />}
        {link && (
          <a className="btn secondary" href={link} target="_blank" rel="noreferrer">
            <ExternalLink /> {t('Open in Telegram')}
          </a>
        )}
        <CodeSlot name="actions" ctx={slotCtx} />
      </PageHead>

      {code.stale && <Notice kind="warn">{rich(t('Some files of this code were uploaded with the bot’s previous token and can no longer be sent. Re-send them with {cmd}.'), { cmd: attach })}</Notice>}
      {!canEdit && <Notice kind="warn">{t('You may not change codes; view only.')}</Notice>}

      <Tabs tabs={tabs} value={sec} onChange={go} label={t('Sections of this code')} />

      {/* Outside the fieldset: sharing works for a view-only admin. */}
      {sec === 'general' && <LinkCard code={code} botUsername={me.bot_username} canEdit={canEdit} />}

      <fieldset disabled={!canEdit || busy} className="panels">
        {/* General: what the code is and when it is available. */}
        <div role="tabpanel" id="panel-general" hidden={sec !== 'general'} className="stack">
          <div className="cols">
            <div className="stack">
              <section className="card">
                <h2>
                  <Settings2 /> {t('Basics')}
                </h2>
                <Field label={t('Title')} hint={t('Only you see the title. Empty means the code itself.')}>
                  <input value={f.title} onChange={(e) => set('title', e.target.value)} />
                </Field>
                <div className="rows">
                  <Switch checked={f.enabled} onChange={(v) => set('enabled', v)} label={t('Enabled')} hint={t('Disabled means nobody can receive it')} />
                </div>
              </section>
              <section className="card">
                <h2>
                  <CalendarClock /> {t('Expiry')}
                </h2>
                <DateTimeField label={t('Stops working on')} value={f.expires} onChange={(v) => set('expires', v)} emptyText={t('Never expires')} />
              </section>
            </div>
            <div className="stack">
              <CodeSlot name="cards" ctx={slotCtx} section="general" />
            </div>
          </div>
          {canEdit && (
            <section className="card danger-zone code-danger">
              <div>
                <h2>
                  <ShieldAlert /> {t('Danger zone')}
                </h2>
                <p className="lead">{t('The code is deleted with all its files and stats. This cannot be undone.')}</p>
              </div>
              <button type="button" className="danger" onClick={() => setConfirm(true)}>
                <Trash2 /> {t('Delete code')}
              </button>
            </section>
          )}
        </div>

        {/* Files: every change applies at once. */}
        <div role="tabpanel" id="panel-files" hidden={sec !== 'files'} className="stack">
          <ItemsCard code={code} canEdit={canEdit} botUsername={me.bot_username} onChanged={onSaved} />
          <CodeSlot name="cards" ctx={slotCtx} section="files" />
        </div>

        {/* Delivery: how the files reach the user. */}
        <div role="tabpanel" id="panel-delivery" hidden={sec !== 'delivery'} className="cols">
          <div className="stack">
            <CodeSlot name="cards" ctx={slotCtx} section="delivery" />
          </div>
          <div className="stack">
            <section className="card">
              <h2>
                <Send /> {t('After delivery')}
              </h2>
              <Field label={t('Auto-delete (seconds)')} hint={t('0 keeps it; at most 172800 (48 hours)')}>
                <input type="number" min={0} max={172800} inputMode="numeric" value={f.autoDelete} onChange={(e) => set('autoDelete', clampInt(e.target.value, 172800))} style={{ maxWidth: 180 }} />
              </Field>
              <p className="muted small" style={{ marginBottom: 0 }}>
                {rich(t('Cover and caption position of each file are in {link}.'), {
                  link: (
                    <button type="button" className="linklike" onClick={() => go('files')}>
                      {t('Files')}
                    </button>
                  ),
                })}
              </p>
            </section>
          </div>
        </div>

        {/* Access: who may receive it. */}
        <div role="tabpanel" id="panel-access" hidden={sec !== 'access'} className="cols">
          <div className="stack">
            <section className="card">
              <h2>
                <KeyRound /> {t('Password')}
              </h2>
              <p className="lead">{code.has_password && !f.removePassword ? t('This code has a password. To change it, type a new one.') : t('This code has no password. Anyone who knows the code can get it.')}</p>
              <Field label={code.has_password ? t('New password') : t('Password')} hint={t('The password itself is never stored, only a scrambled form of it.')}>
                <input type="password" autoComplete="new-password" value={f.password} disabled={f.removePassword} onChange={(e) => set('password', e.target.value)} />
              </Field>
              {code.has_password && (
                <div className="rows">
                  <Switch checked={f.removePassword} onChange={(v) => set('removePassword', v)} label={t('Remove the password')} />
                </div>
              )}
            </section>
            <section className="card">
              <h2>
                <Settings2 /> {t('Limits')}
              </h2>
              <Field label={t('Download cap per user')} hint={t('0 means unlimited')}>
                <input type="number" min={0} inputMode="numeric" value={f.limit} onChange={(e) => set('limit', clampInt(e.target.value))} style={{ maxWidth: 180 }} />
              </Field>
            </section>
            <CodeSlot name="cards" ctx={slotCtx} section="access" />
          </div>
          <div className="stack">
            <section className="card">
              <div className="card-head">
                <h2>
                  <Lock /> {t('Membership lock')}
                </h2>
                <button type="button" className="secondary sm" onClick={() => set('locks', [...f.locks, { chat_id: 0, title: '', url: '' }])}>
                  <Plus /> {t('Channel')}
                </button>
              </div>
              <p className="lead">
                {rich(t('The user must be a member of these channels. Channel id (e.g. {ex}), join link and button title. The bot must be an admin of the channel to check membership.'), {
                  ex: <code>-1001234567890</code>,
                })}
              </p>
              <MemberChannels call={call} onPick={(c) => set('locks', [...f.locks, { chat_id: c.chat_id, title: c.title, url: c.url }])} />
              {f.locks.length === 0 && <p className="muted small">{t('No locks.')}</p>}
              <div className="lock-cards">
                {f.locks.map((l, i) => {
                  const stats = code.locks?.find((x) => x.chat_id === l.chat_id)?.stats
                  return (
                    <div className="lock-card" key={i}>
                      <div className="lock-card-head">
                        <strong>{t('Channel {n}', { n: n(i + 1) })}</strong>
                        <button type="button" className="danger icon" aria-label={t('Delete')} title={t('Delete')} onClick={() => set('locks', f.locks.filter((_, j) => j !== i))}>
                          <Trash2 />
                        </button>
                      </div>
                      <Field label={t('Channel id')}>
                        <input className="ltr" placeholder="-100…" inputMode="numeric" value={l.chat_id === 0 ? '' : String(l.chat_id)} onChange={(e) => setLock(i, { chat_id: Number(e.target.value.replace(/[^-\d]/g, '')) || 0 })} />
                      </Field>
                      <Field label={t('Join link')}>
                        <input className="ltr" placeholder="https://t.me/…" value={l.url} onChange={(e) => setLock(i, { url: e.target.value })} />
                      </Field>
                      <Field label={t('Button title')}>
                        <input value={l.title} onChange={(e) => setLock(i, { title: e.target.value })} />
                      </Field>
                      {stats && (
                        <div className="lock-card-foot">
                          <LockNumbers stats={stats} />
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            </section>
            {platform.length > 0 && (
              <section className="card lock-platform">
                <div className="card-head">
                  <h2>
                    <Star /> {t('Platform sponsor lock')}
                  </h2>
                  <span className="pill off">{t('Read only')}</span>
                </div>
                <PlatformSeats seats={platform} />
              </section>
            )}
          </div>
        </div>
      </fieldset>

      {showStats && seen.has('stats') && (
        <div role="tabpanel" id="panel-stats" hidden={sec !== 'stats'}>
          <CodeStats code={code} />
        </div>
      )}

      <CodeSlot name="after" ctx={slotCtx} />

      <Confirm
        open={confirm}
        title={t('Delete code {slug}', { slug: code.slug })}
        body={t('The code is deleted with all its files and stats. This cannot be undone.')}
        confirmLabel={t('Remove')}
        onConfirm={remove}
        onClose={() => setConfirm(false)}
      />
    </div>
  )
}

function clampInt(v: string, max = Number.MAX_SAFE_INTEGER): number {
  const x = parseInt(v, 10)
  if (isNaN(x) || x < 0) return 0
  return Math.min(x, max)
}
