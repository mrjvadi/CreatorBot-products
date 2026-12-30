// Searchable choice of the hosts and inbounds of every panel.
import { useState } from 'react'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { SearchBox } from '../../components/bits'
import { MAX_LINES, lineKey, panelCount, type SubChoice, type SubItem } from './api'
import { LineText } from './lineText'

type Props = { choices: SubChoice[]; items: SubItem[]; onChange: (v: SubItem[]) => void }

export function LinePicker({ choices, items, onChange }: Props) {
  const { t } = useT()
  const [q, setQ] = useState('')
  const chosen = new Set(items.map(lineKey))
  const needle = q.trim().toLowerCase()
  const shown = choices.filter((c) => !needle || [c.remark, c.panel, c.inbound_name, c.address, c.protocol].join(' ').toLowerCase().includes(needle))
  // a panel that keeps an account in one inbound gives the sub one config only
  const taken = new Map(choices.filter((c) => c.one_only && chosen.has(lineKey(c))).map((c) => [c.panel_id, c.config_id]))
  const toggle = (c: SubChoice) => {
    const key = lineKey(c)
    onChange(chosen.has(key) ? items.filter((i) => lineKey(i) !== key) : [...items, { config_id: c.config_id, inbound: c.inbound, host_id: c.host_id }])
  }
  return (
    <fieldset className="field chips-field">
      <legend className="field-label">{t('Add configs')}</legend>
      {choices.length === 0 ? <p className="muted small">{t('Connect a panel first; its configs appear here.')}</p> : (
        <>
          <SearchBox value={q} onChange={setQ} placeholder={t('Search by host, panel or address')} />
          <ul className="sub-choices">
            {shown.map((c) => {
              const key = lineKey(c)
              const on = chosen.has(key)
              const blocked = !on && (panelCount(items) >= MAX_LINES || (c.one_only && taken.has(c.panel_id) && taken.get(c.panel_id) !== c.config_id))
              return (
                <li key={key}>
                  <label className={'sub-choice' + (blocked ? ' blocked' : '')}>
                    <input type="checkbox" checked={on} disabled={blocked} onChange={() => toggle(c)} />
                    <LineText line={c} />
                  </label>
                </li>
              )
            })}
          </ul>
          {shown.length === 0 && <p className="muted small">{t('Nothing matches “{q}”.', { q })}</p>}
          {panelCount(items) >= MAX_LINES && <span className="hint">{t('A sub holds at most {n} configs.', { n: n(MAX_LINES) })}</span>}
        </>
      )}
    </fieldset>
  )
}
