import { api } from '../../api'
import { useT } from '@kit/i18n'
import { useLoad } from '@kit/lib'
import { Notice } from '@kit/ui'

/**
 * Says, next to the address fields of a panel, where a customer's link comes
 * from: an owner who wants their own domain must connect it to the bot, not
 * type it here.
 */
export function OwnDomain() {
  const { t } = useT()
  const [own] = useLoad(() => api.ownAddress(), [])
  if (own.state !== 'ok') return null
  const { public_url: url, page_on: served, page_off: switchedOff } = own.data

  if (url && served) {
    return (
      <Notice kind="ok">
        {t('Customers get their link on this bot’s own address. You do not need to type it below.')}{' '}
        <bdi className="wrap" dir="ltr">{url}</bdi>
      </Notice>
    )
  }
  // Only the panel served under the main panel (/bots/<instance>/) can link to the bot's page there.
  const bot = /^\/bots\/([^/]+)/.exec(window.location.pathname)?.[1]
  return (
    <Notice kind="info">
      {t('A domain typed below only replaces text in links. It must already point to your VPN panel or CDN.')}{' '}
      {switchedOff
        ? t('To get links on the bot’s own address, switch on the subscription page in Features.')
        : t('For links on your own domain, connect it first in My bots → Address & domain.')}{' '}
      {bot && !switchedOff && (
        <a href={`/#/bots/${bot}?tab=domains`}>{t('Open Address & domain')}</a>
      )}
    </Notice>
  )
}
