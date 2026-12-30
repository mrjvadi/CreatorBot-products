import { useId } from 'react'
import type { Folder } from '../../api/folders'
import { useT } from '@kit/i18n'
import { buildTree, flatten } from './tree'

// A folder dropdown with the tree shown by indentation. `disabled` maps a
// folder id to the reason it cannot be chosen (the option stays visible, so
// the admin sees why, instead of it silently missing).
export function FolderSelect({
  folders,
  value,
  onChange,
  disabled = {},
  rootLabel,
  label,
  busy,
}: {
  folders: Folder[]
  value: string
  onChange: (id: string) => void
  disabled?: Record<string, string>
  rootLabel: string
  label: string
  busy?: boolean
}) {
  const { t } = useT()
  const id = useId()
  const rows = flatten(buildTree(folders))
  return (
    <label className="field" htmlFor={id}>
      <span className="field-label">{label}</span>
      <select id={id} value={value} disabled={busy} onChange={(e) => onChange(e.target.value)}>
        <option value="">{rootLabel}</option>
        {rows.map(({ folder, depth }) => (
          <option key={folder.id} value={folder.id} disabled={!!disabled[folder.id]}>
            {'  '.repeat(depth - 1)}
            {depth > 1 ? '› ' : ''}
            {folder.title}
            {disabled[folder.id] ? ` (${t(disabled[folder.id]!)})` : ''}
          </option>
        ))}
      </select>
    </label>
  )
}
