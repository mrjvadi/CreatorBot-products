import { useT } from '@kit/i18n'
import type { ChatTag } from '../../bannerApi'
import { pathName, treeRows } from '../../lib/tagTree'

type Props = { tags: ChatTag[]; value: number; exclude: Set<number>; disabled: boolean; label: string; onChange: (id: number) => void }

/** The tag a tag sits under; a tag and the ones below it are not offered (that would loop). */
export function ParentSelect({ tags, value, exclude, disabled, label, onChange }: Props) {
  const { t } = useT()
  return (
    <select aria-label={label} value={value} disabled={disabled} onChange={(e) => onChange(Number(e.target.value))}>
      <option value={0}>{t('No parent (top level)')}</option>
      {treeRows(tags)
        .filter((r) => !exclude.has(r.tag.id))
        .map((r) => (
          <option key={r.tag.id} value={r.tag.id}>
            {pathName(tags, r.tag.id)}
          </option>
        ))}
    </select>
  )
}
