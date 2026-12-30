// Channel tags as chips in tree order. A tag under another shows its path («سرگرمی › فیلم»), so the chips can wrap in one flow and still read as a tree.
import { useT } from '@kit/i18n'
import { Chip } from '@kit/ui'
import type { ChatTag } from '../bannerApi'
import { pathName, treeRows } from '../lib/tagTree'

type Props = { tags: ChatTag[]; chosen: number[]; onToggle: (id: number) => void; label: string; disabled?: boolean }

export function TagPick({ tags, chosen, onToggle, label, disabled }: Props) {
  const { t } = useT()
  const rows = treeRows(tags)
  if (rows.length === 0) return <p className="muted small">{t('There is no channel tag yet.')}</p>
  return (
    <div className="chips tag-pick" role="group" aria-label={label}>
      {rows.map(({ tag }) => (
        <Chip key={tag.id} pressed={chosen.includes(tag.id)} onClick={() => (disabled ? undefined : onToggle(tag.id))}>
          {pathName(tags, tag.id)}
        </Chip>
      ))}
    </div>
  )
}
