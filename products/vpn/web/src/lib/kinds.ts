// The panel software the bot can sell from, and which credentials each takes.
import type { PanelKind } from '../api'

export const KIND: Record<string, string> = {
  marzban: 'Marzban', marzneshin: 'Marzneshin', xui: '3x-ui', hiddify: 'Hiddify', pasarguard: 'PasarGuard', manual: 'Manual stock',
}
export const KINDS = Object.keys(KIND) as PanelKind[]

type Spec = { needsUser: boolean; needsToken: boolean }
export const SPEC: Record<PanelKind, Spec> = {
  marzban: { needsUser: true, needsToken: false },
  pasarguard: { needsUser: true, needsToken: false },
  marzneshin: { needsUser: true, needsToken: false },
  xui: { needsUser: true, needsToken: false },
  hiddify: { needsUser: false, needsToken: true },
  manual: { needsUser: false, needsToken: false },
}
