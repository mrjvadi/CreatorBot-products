import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import 'vazirmatn/Vazirmatn-Variable-font-face.css'
import '@kit/styles/tokens.css'
import '@kit/styles/base.css'
import '@kit/miniapp/miniapp.css'
import './app.css'
import '@kit/styles/shadcn.css'
import { MotionProvider } from '@kit/components/motion'
import { start } from '@kit/miniapp/telegram'
import { followTheme } from '@kit/miniapp/theme'
import { App } from './App'

start()
followTheme()
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <MotionProvider><App /></MotionProvider>
  </StrictMode>,
)
