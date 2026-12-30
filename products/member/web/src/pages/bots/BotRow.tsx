import { useState } from 'react'
import { AlertTriangle, Bot, CheckCircle2, Link2, Loader2, RefreshCw, Unplug, XCircle } from 'lucide-react'
import { deliveryProblem, linkProblem, linkStanding, NotDeliveredError, STEPS, type SelfInfo, type Step } from '@kit/pairing'
import { pairing } from '../../api'
import { useT } from '@kit/i18n'
import { describe, when } from '@kit/lib'
import { Confirm, Notice, useToast } from '@kit/ui'
import type { BotRow as Row } from './useBots'

type Props = { row: Row; mine: SelfInfo; canEdit: boolean; onChanged: () => void }

const PRODUCT: Record<string, string> = { uploader: 'Uploader bot', guardian: 'Guardian bot' }
const STEP_TEXT: Record<Step, string> = {
  identify: 'Reading the other bot',
  create: 'Making the key',
  send: 'Giving the key to the other bot',
  confirm: 'Confirming here',
}

/** One of the owner's bots: its pairing standing and the one action that fits it. */
export function BotRow({ row, mine, canEdit, onChanged }: Props) {
  const { t } = useT()
  const toast = useToast()
  const [step, setStep] = useState<Step | null>(null)
  const [error, setError] = useState('')
  const [confirming, setConfirming] = useState(false)
  const { bot, pair } = row
  const s = linkStanding(pair)
  const busy = step !== null
  const reachable = row.address !== null || pair !== null

  async function run(op: (on: (s: Step) => void) => Promise<unknown>, done: string) {
    setError('')
    setStep('identify')
    try {
      await op(setStep)
      toast('ok', t(done))
    } catch (e) {
      setError(e instanceof NotDeliveredError ? deliveryProblem(e) : describe(e))
    } finally {
      setStep(null)
      onChanged()
    }
  }

  async function disconnect() {
    setConfirming(false)
    if (!pair) return
    setStep('confirm')
    try {
      const told = await pairing.disconnect(pair, bot?.instance ?? null, mine.address)
      toast(told ? 'ok' : 'error', t(told ? 'Disconnected' : 'Disconnected here, but the other bot could not be told. Disconnect this bot there too.'))
    } catch (e) {
      setError(describe(e))
    } finally {
      setStep(null)
      onChanged()
    }
  }

  const title = bot?.title || pair?.label || ''
  const username = pair?.username
  return (
    <section className="card bot-row">
      <header className="bot-head">
        <span className={'row-ico ' + (s.tone === 'idle' ? '' : s.tone)} aria-hidden>
          <Bot />
        </span>
        <div className="grow">
          <div className="title">{title}</div>
          <div className="meta">
            <span>{t(PRODUCT[bot?.product ?? pair?.product ?? ''] ?? 'Bot')}</span>
            {username && <bdi dir="ltr">@{username}</bdi>}
          </div>
        </div>
        <span className={'pill ' + (s.tone === 'idle' ? '' : s.tone)}>
          {s.tone === 'ok' ? <CheckCircle2 aria-hidden /> : s.tone === 'warn' ? <AlertTriangle aria-hidden /> : <Unplug aria-hidden />} {t(s.label)}
        </span>
      </header>

      {pair?.connected && (
        <dl className="bot-facts">
          <div><dt>{t('Connected since')}</dt><dd>{when(pair.connected_at)}</dd></div>
          <div><dt>{t('Last seen')}</dt><dd>{when(pair.last_seen_at)}</dd></div>
        </dl>
      )}
      {pair?.last_error && <Notice kind="warn">{t(linkProblem(pair.last_error))}</Notice>}
      {!reachable && <Notice kind="warn">{t('This bot cannot be reached, so it cannot be connected now.')}</Notice>}
      {!bot && <p className="muted small">{t('This bot is no longer in your list.')}</p>}

      {busy && (
        <ul className="steps" aria-live="polite">
          {STEPS.map((x) => (
            <li key={x} className={STEPS.indexOf(x) < STEPS.indexOf(step) ? 'done' : x === step ? 'now' : ''}>
              {STEPS.indexOf(x) < STEPS.indexOf(step) ? <CheckCircle2 size={16} aria-hidden /> : x === step ? <Loader2 size={16} className="spin" aria-hidden /> : <span className="dot" />}
              {t(STEP_TEXT[x])}
            </li>
          ))}
        </ul>
      )}
      {error && (
        <Notice kind="error">
          <XCircle className="sr-only" aria-hidden /> {t(error)}
          {pair && !pair.connected && ` ${t('Press “Try again”.')}`}
        </Notice>
      )}

      {canEdit && (
        <div className="btn-row">
          {!pair && bot && (
            <button type="button" disabled={busy || !reachable} onClick={() => run((on) => pairing.connect(bot, mine, on), 'The bot is connected now')}>
              {busy ? <Loader2 className="spin" /> : <Link2 />} {t('Connect')}
            </button>
          )}
          {pair && bot && !(pair.connected && !pair.rotating) && (
            <button type="button" disabled={busy} onClick={() => run((on) => pairing.retry(bot, pair, mine, on), 'The bot is connected now')}>
              {busy ? <Loader2 className="spin" /> : <RefreshCw />} {t('Try again')}
            </button>
          )}
          {pair && (
            <button type="button" className="danger" disabled={busy} onClick={() => setConfirming(true)}>
              <Unplug /> {t('Disconnect')}
            </button>
          )}
        </div>
      )}
      <Confirm
        open={confirming}
        title={t('Disconnect {name}', { name: title })}
        body={t('The bot stops asking this one about channels. You can connect it again later.')}
        confirmLabel={t('Disconnect')}
        onClose={() => setConfirming(false)}
        onConfirm={disconnect}
      />
    </section>
  )
}
