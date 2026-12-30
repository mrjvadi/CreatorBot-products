import type { ApiError } from '@kit/miniapp/client'
import { useT } from '../i18n'

/** The server's own sentence, or one of ours for a failure it never saw. */
export function useErrorText() {
  const { t } = useT()
  return (e: ApiError) => {
    if (e.text) return e.text
    if (e.code === 'network' || e.code === 'timeout') return t('error.network')
    return t('error.generic')
  }
}
