import { useState } from 'react'
import { Loader2, Tag as TagIcon } from 'lucide-react'
import { api, type Tag } from '../../api'
import { useT } from '@kit/i18n'
import { describe } from '@kit/lib'
import { Chip, Notice, useToast } from '@kit/ui'

type Props = { address: string; tags: Tag[]; chosen: number[]; onSaved: () => void }

/** A bot's tags as chips; each click saves at once. */
export function BotTags({ address, tags, chosen, onSaved }: Props) {
  const { t } = useT()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function flip(id: number) {
    setBusy(true)
    setError('')
    try {
      await api.setBotTags(address, chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id])
      toast('ok', t('Tags saved. They reach the bots within a minute.'))
      onSaved()
    } catch (e) {
      setError(describe(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="bot-tags">
      <span className="field-label">
        <TagIcon aria-hidden /> {t('Tags')} {busy && <Loader2 className="spin" size={14} aria-hidden />}
      </span>
      {tags.length === 0 ? (
        <p className="muted small">{t('You have no tag yet. Make one below.')}</p>
      ) : (
        <div className="chips" role="group" aria-label={t('Tags')}>
          {tags.map((x) => (
            <span key={x.id} aria-disabled={busy}>
              <Chip pressed={chosen.includes(x.id)} onClick={() => !busy && void flip(x.id)}>
                {x.name}
              </Chip>
            </span>
          ))}
        </div>
      )}
      {error && <Notice kind="error">{t(error)}</Notice>}
    </div>
  )
}
