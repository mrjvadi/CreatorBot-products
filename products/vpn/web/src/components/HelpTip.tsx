import { useT } from '@kit/i18n'
import { HELP, type HelpId } from '../help'

/** The «?» under a field that needs a word more than its hint. */
export function HelpTip({ id }: { id: HelpId }) {
  const { t } = useT()
  return (
    <details className="help-tip">
      <summary><span className="help-mark" aria-hidden>{t('?')}</span> {t('Help: {name}', { name: t(HELP[id].title) })}</summary>
      <p>{t(HELP[id].text)}</p>
    </details>
  )
}
