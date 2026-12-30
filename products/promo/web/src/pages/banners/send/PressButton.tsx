import { Loader2, type LucideIcon } from 'lucide-react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Notice } from '@kit/ui'
import type { usePress } from './usePress'

/** The button of a press, with what went wrong and what to do about it. */
export function PressButton({ press, label, icon: Icon, disabled, onPress }: { press: ReturnType<typeof usePress>; label: string; icon: LucideIcon; disabled?: boolean; onPress: () => void }) {
  const { t } = useT()
  return (
    <>
      {press.error && <Notice kind={press.uncertain ? 'warn' : 'error'}>{t(press.error)}</Notice>}
      {press.uncertain ? (
        <button type="button" className="secondary" onClick={press.looked}>
          {t('I looked; it is not there')}
        </button>
      ) : (
        <button type="button" disabled={disabled || press.busy || press.wait > 0} onClick={onPress}>
          {press.busy ? <Loader2 className="spin" aria-hidden /> : <Icon aria-hidden />}
          {press.wait > 0 ? t('Wait {n} seconds', { n: n(press.wait) }) : label}
        </button>
      )}
    </>
  )
}
