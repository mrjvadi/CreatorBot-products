import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { panelConfig } from '../../webkit/vite.shared'

// The panels' settings with this app's own output: served under /app/ on the
// public address, assets named by content because the server marks them immutable.
const shared = panelConfig({ appDir: import.meta.dirname, plugins: [react(), tailwindcss()], apiPort: 8092 })

export default defineConfig({
  ...shared,
  base: '/app/',
  resolve: {
    ...shared.resolve,
    alias: { ...shared.resolve?.alias, 'qrcode-generator': `${import.meta.dirname}/node_modules/qrcode-generator` },
  },
  build: {
    outDir: '../internal/webapp/dist',
    emptyOutDir: true,
    sourcemap: false,
    assetsInlineLimit: 0,
  },
  server: { fs: shared.server?.fs, proxy: { '/app/api': 'http://127.0.0.1:8092' } },
})
