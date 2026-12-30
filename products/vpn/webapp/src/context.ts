// What every screen has: the API, the session, and the card details already asked for.

import { createContext, useContext } from 'react'
import type { Api, Card, Me } from './api'

export type App = { api: Api; me: Me; cards: Map<number, Card> }

export const AppContext = createContext<App | null>(null)

export function useApp(): App {
  const app = useContext(AppContext)
  if (!app) throw new Error('app: no context')
  return app
}
