// A fake channel post with the link buttons under it, the way Telegram draws them.
import { Link2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import type { ButtonRows } from '../bannerApi'

type Props = { rows: ButtonRows; channel: string; label: string; banner?: boolean }

export function PostPreview({ rows, channel, label, banner }: Props) {
  const { t } = useT()
  const shown = rows.filter((r) => r.length > 0)
  return (
    <figure className="post-preview" aria-label={label}>
      <div className="post">
        <b>{channel}</b>
        <div className="post-lines" aria-hidden>
          <i /> <i /> <i className="short" />
        </div>
        <span className="post-time">{banner ? t('Banner') : t('Post')}</span>
      </div>
      {shown.length > 0 ? (
        <div className="kb" aria-hidden>
          {shown.map((row, r) => (
            <div key={r} className="kb-row">
              {row.map((b, c) => (
                <span key={c} className="kb-btn">
                  <Link2 aria-hidden /> {b.text.trim() || t('Button text')}
                </span>
              ))}
            </div>
          ))}
        </div>
      ) : (
        <p className="muted small">{t('Without buttons the post stays as it is.')}</p>
      )}
    </figure>
  )
}
