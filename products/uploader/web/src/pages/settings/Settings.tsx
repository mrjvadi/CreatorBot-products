import { useEffect, useState } from 'react'
import { ChevronLeft, DatabaseBackup, Megaphone, MessageSquareText, Save } from 'lucide-react'
import { api, type Settings } from '../../api'
import { useMe } from '../../App'
import { useT } from '@kit/i18n'
import { describe, Link, n, useLoad } from '@kit/lib'
import { PromoAds } from '@kit/promo'
import { Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import { call } from '../../api/core'
import { PlatformSeats } from '../platform/Platform'
import { SettingsSlot } from './slots'

export function SettingsPage() {
  const { t } = useT()
  const [s, reload, setS] = useLoad(() => api.settings(), [])
  if (s.state === 'loading') return <Skeleton rows={6} />
  if (s.state === 'error') return <Notice kind="error" retry={reload}>{t(s.error)}</Notice>
  return <Form s={s.data} onSaved={setS} />
}

function Form({ s, onSaved }: { s: Settings; onSaved: (s: Settings) => void }) {
  const { t } = useT()
  const me = useMe()
  const toast = useToast()
  const [welcome, setWelcome] = useState(s.welcome)
  const [offered, setOffered] = useState(s.offered)
  const [busy, setBusy] = useState(false)
  const slotCtx = { settings: s, canEdit: me.perms.settings }
  useEffect(() => {
    setWelcome(s.welcome)
    setOffered(s.offered)
  }, [s])

  async function save() {
    setBusy(true)
    try {
      onSaved(await api.saveSettings({ welcome, offered }))
      toast('ok', t('Saved'))
    } catch (e) {
      toast('error', t(describe(e)))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={'page-stack' + (me.perms.settings ? ' has-sticky' : '')}>
      <PageHead title={t('Welcome and ad slots')} sub={t('Start message and ad-slot sales.')}>
        {me.perms.settings && (
          <span className="desktop-only">
            <button type="button" onClick={save} disabled={busy}>
              <Save /> {t('Save')}
            </button>
          </span>
        )}
      </PageHead>

      <fieldset disabled={!me.perms.settings || busy} className="st-fieldset">
        <section className="card">
          <div className="card-head">
            <div className="st-title">
              <span className="row-ico" aria-hidden><MessageSquareText /></span>
              <div>
                <h2>{t('Welcome message')}</h2>
                <p className="lead">{t('What a user sees when they open the bot without a code.')}</p>
              </div>
            </div>
          </div>
          <div className="cols two-one">
            <Field label={t('/start text')}>
              <textarea rows={6} value={welcome} onChange={(e) => setWelcome(e.target.value)} />
            </Field>
            <div className="st-preview" aria-label={t('Preview')}>
              <div className="muted small">{t('Preview')}</div>
              <div className="st-bubble">{welcome.trim() ? welcome : <span className="muted">—</span>}</div>
            </div>
          </div>
        </section>

        <section className="card">
          <div className="card-head">
            <div className="st-title">
              <span className="row-ico violet" aria-hidden><Megaphone /></span>
              <div>
                <h2>{t('Platform buttons')}</h2>
                <p className="lead">
                  {s.free
                    ? t('On a free bot the platform may keep its own membership buttons. On top of that you can offer up to {n} more slots for sale. Unsold slots are not shown to users.', { n: n(s.max_offered) })
                    : t('This bot is on a paid plan: the platform uses it only if you allow it. Choose how many membership buttons (up to {n}) the platform may place; sponsors fill them and the income goes to your wallet. Zero means none.', { n: n(s.max_offered) })}
                </p>
              </div>
            </div>
          </div>
          <div className="st-kpis">
            <div className="kv"><span className="muted small">{t('Slots offered')}</span><b className="num">{n(s.offered)}</b><span className="muted small">{t('of at most {n}', { n: n(s.max_offered) })}</span></div>
            <div className="kv"><span className="muted small">{t('Sold right now')}</span><b className="num">{n(s.sold.length)}</b><span className="muted small">{s.sold.length ? t('Its income goes to your wallet') : t('No buyer yet')}</span></div>
          </div>
          <PlatformSeats seats={s.platform ?? []} />
          {s.free && (s.platform ?? []).some((p) => !p.offered) && <p className="muted small">{t('The first platform button is the main sponsor: that is the price of the free plan.')}</p>}
          <Field label={s.free ? t('Number of slots offered') : t('Buttons the platform may use')}>
            <input
              type="number"
              min={0}
              max={s.max_offered}
              inputMode="numeric"
              value={offered}
              onChange={(e) => setOffered(Math.max(0, Math.min(s.max_offered, parseInt(e.target.value, 10) || 0)))}
              style={{ maxWidth: 160 }}
            />
          </Field>
          <h3 className="st-sub">{t('Sold right now')}</h3>
          {s.sold.length === 0 ? (
            <p className="muted small">{t('Nothing sold yet.')}</p>
          ) : (
            <ul className="items">
              {s.sold.map((sl) => (
                <li key={sl.chat_id}>
                  <span style={{ flex: 1 }}>{sl.title || <span className="muted">{t('no title')}</span>}</span>
                  <code>{sl.chat_id}</code>
                </li>
              ))}
            </ul>
          )}
        </section>
      </fieldset>

      <div className="grid">
        <SettingsSlot name="cards" ctx={slotCtx} />
        <Link to="/backup" className="card span-6 st-link">
          <span className="row-ico teal" aria-hidden><DatabaseBackup /></span>
          <div className="grow">
            <h2>{t('Backup and storage channel')}</h2>
            <p className="lead">{t('A JSON file with codes, locks, hashed passwords, settings and admins. Files are not in it: a Telegram file id only works for this token; on another bot, re-send them.')}</p>
          </div>
          <ChevronLeft className="chev flip-ltr" aria-hidden />
        </Link>
      </div>

      <SettingsSlot name="after" ctx={slotCtx} />

      <PromoAds call={call} canManage={me.perms.settings} />

      {me.perms.settings && (
        <div className="actions sticky mobile-only">
          <button type="button" onClick={save} disabled={busy}>
            <Save /> {t('Save')}
          </button>
        </div>
      )}
    </div>
  )
}
