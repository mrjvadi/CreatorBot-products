import { Gem, Loader2, SearchCheck } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Notice, Switch } from '@kit/ui'
import { tehranStamp } from '../../lib/format'
import type { Premium } from '../../bannerApi'
import { usePremium, type PremiumTest } from './usePremium'

type Props = { premium: boolean; hasEmoji: boolean; disabled: boolean; onChange: (v: boolean) => void }

/** What premium text can do for this bot, said plainly, and the test that finds out. */
function Verdict({ last, asked, hasEmoji }: { last: Premium; asked: boolean; hasEmoji: boolean }) {
  const { t } = useT()
  if (!last.checked) return <Notice kind="info">{t('This bot has not been checked yet. Press “Check” to find out whether it can post premium emoji.')}</Notice>
  if (!last.capable) {
    return (
      <Notice kind="warn">
        {t('This bot can not post premium emoji in channels (it needs an extra Fragment username).')}{' '}
        {asked ? t('The banner goes out with normal emoji.') : t('Banners go out with normal emoji.')}
      </Notice>
    )
  }
  return <Notice kind="ok">{asked && !hasEmoji ? t('The bot can, but the text of this banner has no premium emoji.') : t('The bot can post premium emoji in channels.')}</Notice>
}

function CheckRow({ p }: { p: PremiumTest }) {
  const { t } = useT()
  const busy = p.run.busy !== null
  if (p.channels.length === 0) return <p className="muted small">{t('The bot is not an admin of any channel with every right yet, so it can not be tested.')}</p>
  return (
    <div className="premium-check">
      <label className="field">
        <span className="field-label">{t('Test in channel')}</span>
        <select value={p.chat} disabled={busy} onChange={(e) => p.pick(Number(e.target.value))}>
          {p.channels.map((c) => <option key={c.chat_id} value={c.chat_id}>{c.title}</option>)}
        </select>
        <span className="hint">{t('The bot posts one test message with a premium emoji there, reads the result and deletes it.')}</span>
      </label>
      <button type="button" className="secondary" disabled={busy} onClick={() => void p.check()}>
        {busy ? <Loader2 className="spin" /> : <SearchCheck aria-hidden />} {t('Check')}
      </button>
    </div>
  )
}

export function PremiumSection({ premium, hasEmoji, disabled, onChange }: Props) {
  const { t } = useT()
  const p = usePremium()
  const last = p.last.state === 'ok' ? p.last.data : null
  return (
    <section className="card" aria-labelledby="b-prem">
      <div className="card-head">
        <h2 id="b-prem"><Gem aria-hidden /> {t('Premium text')}</h2>
        {last?.checked && <span className={'pill ' + (last.capable ? 'ok' : 'warn')}>{last.capable ? t('Can') : t('Can not')}</span>}
      </div>
      <Switch
        checked={premium}
        disabled={disabled}
        label={t('Keep the premium emoji of the post')}
        hint={hasEmoji ? t('The custom emoji of the post are kept in the channel.') : t('The post this banner copies has no premium emoji yet.')}
        onChange={onChange}
      />
      {p.last.state === 'loading' && <p className="muted small">{t('Loading')}</p>}
      {p.last.state === 'error' && <Notice kind="error">{t(p.last.error)}</Notice>}
      {last && <Verdict last={last} asked={premium} hasEmoji={hasEmoji} />}
      {last?.checked && <p className="muted small">{t('Last checked {when}', { when: tehranStamp(last.checked_at) })}</p>}
      <CheckRow p={p} />
      {p.run.error && <Notice kind="error">{t(p.run.error)}</Notice>}
    </section>
  )
}
