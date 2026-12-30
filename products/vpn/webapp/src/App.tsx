import { useEffect, useMemo, useState } from 'react'
import { House, Plus, Server, Wallet as WalletIcon } from 'lucide-react'
import { ApiError } from '@kit/miniapp/client'
import { RouterProvider, useRouter } from '@kit/miniapp/router'
import { initData, launchLanguage } from '@kit/miniapp/telegram'
import { Skeleton, TabBar } from '@kit/miniapp/ui'
import { createApi, type Card, type Me } from './api'
import { Gate } from './components/Gate'
import { AppContext } from './context'
import { I18nProvider, useT } from './i18n'
import { Screen } from './screens'

export function App() {
  return (
    <I18nProvider initial={launchLanguage() || 'fa'}>
      <Root />
    </I18nProvider>
  )
}

function Root() {
  const { setLang } = useT()
  const [me, setMe] = useState<Me | null>(null)
  const [refusal, setRefusal] = useState<ApiError | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [api] = useState(() => createApi(setRefusal))
  const cards = useMemo(() => new Map<number, Card>(), [])

  useEffect(() => {
    if (!initData) return
    let live = true
    api.session().then(
      (s) => {
        if (!live) return
        setLang(s.lang)
        document.title = s.bot.title
        setMe(s)
      },
      (e: unknown) => live && setRefusal(e instanceof ApiError ? e : new ApiError(0, 'network')),
    )
    return () => {
      live = false
    }
  }, [api, attempt, setLang])

  const retry = () => {
    setRefusal(null)
    setAttempt((n) => n + 1)
  }
  if (!initData || refusal) return <Gate refusal={refusal} retry={retry} />
  if (!me) return <main className="m-page"><Skeleton blocks={[84, 168, 56, 56]} /></main>
  return (
    <AppContext.Provider value={{ api, me, cards }}>
      <RouterProvider home="home">
        <Shell />
      </RouterProvider>
    </AppContext.Provider>
  )
}

const TABS = [
  { id: 'home', key: 'tab.home', icon: House },
  { id: 'services', key: 'tab.services', icon: Server },
  { id: 'buy', key: 'tab.buy', icon: Plus },
  { id: 'wallet', key: 'tab.wallet', icon: WalletIcon },
] as const

function Shell() {
  const { screen, depth, tab } = useRouter()
  const { t } = useT()
  const root = depth === 1
  return (
    <>
      <main className={`m-page${root ? ' m-with-tabs' : ''}`}>
        <Screen key={`${screen.name}:${screen.params.id ?? ''}`} name={screen.name} params={screen.params} />
      </main>
      {root && <TabBar label={t('tab.label')} active={screen.name} onPick={tab} items={TABS.map((x) => ({ id: x.id, label: t(x.key), icon: x.icon }))} />}
    </>
  )
}
