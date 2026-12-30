// Import order is the CSS cascade order: the app's pages (and their css) first,
// then the kit's styles, then app.css last, as the panels have always loaded.
import { App } from './App'
import { mount } from '@kit/boot'
import { registerTgsPlayer } from '@kit/emoji'
import './app.css'
import './banners.css'

// Animated premium emoji move; the player is loaded only when one is shown.
registerTgsPlayer(() => import('lottie-web/build/player/lottie_light').then((m) => m.default))
mount(App)
