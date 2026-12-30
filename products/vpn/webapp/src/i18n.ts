import { createI18n } from '@kit/miniapp/i18n'
import en from './i18n/en.json'
import fa from './i18n/fa.json'

export type Key = keyof typeof fa

const dictionaries: Record<string, Record<Key, string>> = { fa, en }

export const { Provider: I18nProvider, useT } = createI18n<Key>(dictionaries)
