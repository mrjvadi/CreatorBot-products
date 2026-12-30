import { LocksPage, type LocksVariant } from '@kit/forcejoin'
import { useT } from '@kit/i18n'
import { n, useLoad } from '@kit/lib'
import { Notice } from '@kit/ui'
import { api, call } from '../../api'

/** kit/forcejoin's page, with the pool bot to make admin and each join button's record. */
export function JoinPage() {
  const { t } = useT()
  const [data] = useLoad(() => api.join(), [])
  const info = data.state === 'ok' ? data.data : null
  const pool = info?.pool[0]
  const variant: LocksVariant = {
    title: 'Forced join',
    sub: 'Asked before spending and sending. Balance, withdrawal, renewal and confirmed payments stay open.',
    addHint: 'First make a member bot of the pool an admin of the channel. It is checked now.',
    channelHint: 'The number of the channel, starting with -100.',
    verdictOk: 'A pool bot is admin',
    verdictBad: 'No pool bot can check it',
    unchecked: 'No pool bot can check {n} channel. Until one can, people pass it.',
    top: pool && (
      <Notice kind="info">
        {t('Pool bot to add as admin')}: <a className="ltr" href={pool.add_url} target="_blank" rel="noreferrer">@{pool.username}</a>
      </Notice>
    ),
    meta: (lock) => {
      const c = info?.counts.find((x) => x.lock_id === lock.id)
      return <span>{t('Seen by {v}, joined {m}', { v: n(c?.viewers ?? 0), m: n(c?.members ?? 0) })}</span>
    },
  }
  return <LocksPage call={call} variant={variant} />
}
