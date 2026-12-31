// How one line of a sub is named: the host (or the panel's own line), its
// panel and inbound.
import { useT } from '@kit/i18n'
import type { InfoLine, SubChoice } from './api'

export function LineText({ line }: { line: SubChoice | undefined }) {
  const { t } = useT()
  if (!line) return <span className="sub-line-text"><span className="title">{t('A line that is gone')}</span></span>
  return (
    <span className="sub-line-text">
      <span className="title">{line.remark || t('The panel’s own line')}{line.off && <span className="pill off">{t('Off')}</span>}</span>
      <span className="meta">
        <span className="pill info">{line.panel}</span>
        <bdi dir="ltr">{[line.inbound_name, line.address].filter(Boolean).join(' · ')}</bdi>
        {!line.remark && <span>{t('No host: the panel’s address and name are sent; renaming a host does not change this line.')}</span>}
      </span>
    </span>
  )
}

export function InfoText({ line, name }: { line: InfoLine; name: string }) {
  const { t } = useT()
  return (
    <span className="sub-line-text">
      <span className="title"><bdi>{name}</bdi></span>
      <span className="meta">
        <span className="pill warn">{t('Display')}</span>
        {!line.enabled && <span className="pill off">{t('Off')}</span>}
      </span>
    </span>
  )
}
