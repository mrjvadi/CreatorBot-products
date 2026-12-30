import { useState } from 'react'
import { BotTexts } from '@kit/bottext'
import { useT } from '@kit/i18n'
import { Tabs } from '@kit/ui'
import { call } from '../../api/core'
import { Menu } from './Menu'
import './texts.css'

type Part = 'texts' | 'menu'

// One place for what the bot shows: the words of every message and button, and
// which menu buttons and small features are on.
export function TextsPage() {
  const { t } = useT()
  const [part, setPart] = useState<Part>('texts')
  return (
    <div className="page-stack">
      <Tabs
        label={t('Texts and menu')}
        value={part}
        onChange={setPart}
        tabs={[
          { key: 'texts', label: t('Texts and buttons') },
          { key: 'menu', label: t('Menu and features') },
        ]}
      />
      {part === 'texts' ? <BotTexts call={call} /> : <Menu />}
    </div>
  )
}
