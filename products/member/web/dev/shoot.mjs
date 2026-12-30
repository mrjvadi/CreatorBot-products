// Screenshots of every page, light and dark, desktop and phone, from the
// fixture server:  node dev/shoot.mjs [outDir] [only]
// Also prints pages that scroll sideways at 360px.
import { spawn } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { start } from './fixtures.mjs'

const OUT = process.argv[2] || path.resolve(import.meta.dirname, '../../../../design-review/redesign/shots/member')
const ONLY = process.argv[3] || ''
const PAGES = ['dashboard:/', 'channels:/channels', 'bots:/bots', 'stats:/stats', 'admins:/admins', 'settings:/settings']
const VIEWS = { d: { w: 1280, h: 800, dpr: 1, mobile: false }, m: { w: 390, h: 844, dpr: 2, mobile: true } }
const PORT = 8412
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const server = await start(PORT)
const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'member-shoot-'))
const chrome = spawn('google-chrome', ['--headless=new', '--no-sandbox', '--disable-gpu', '--hide-scrollbars', '--remote-debugging-port=9422', `--user-data-dir=${profile}`, 'about:blank'], { stdio: 'ignore' })
let ws
for (let i = 0; i < 60 && !ws; i++) {
  try { const l = await (await fetch('http://127.0.0.1:9422/json')).json(); const p = l.find((t) => t.type === 'page'); if (p) ws = new WebSocket(p.webSocketDebuggerUrl) } catch { /* chrome is still starting */ }
  await sleep(250)
}
if (ws.readyState !== WebSocket.OPEN) await new Promise((r) => (ws.onopen = r))
let id = 0; const pending = new Map()
ws.onmessage = (e) => { const m = JSON.parse(e.data); pending.get(m.id)?.(m); pending.delete(m.id) }
const send = (method, params = {}) => new Promise((ok) => { const i = ++id; pending.set(i, ok); ws.send(JSON.stringify({ id: i, method, params })) })
const ev = async (expr) => (await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true })).result?.result?.value
const view = (v, h = v.h) => send('Emulation.setDeviceMetricsOverride', { width: v.w, height: h, deviceScaleFactor: v.dpr, mobile: v.mobile })

async function open(url, v) {
  await view(v)
  await send('Page.navigate', { url: 'about:blank' }); await sleep(100)
  await send('Page.navigate', { url }); await sleep(1800)
}
async function shot(file, v) {
  for (let k = 0; k < 3; k++) { await view(v, Math.min(3000, Math.max(v.h, await ev('document.documentElement.scrollHeight')))); await sleep(300) }
  fs.writeFileSync(file, Buffer.from((await send('Page.captureScreenshot', { format: 'png' })).result.data, 'base64'))
}

fs.mkdirSync(OUT, { recursive: true })
await send('Page.enable')
for (const entry of PAGES) {
  const [name, route] = entry.split(':')
  if (ONLY && name !== ONLY) continue
  for (const theme of ['light', 'dark']) for (const [k, v] of Object.entries(VIEWS)) {
    await open(`http://127.0.0.1:${PORT}/?theme=${theme}&lang=fa#${route}`, v)
    await shot(`${OUT}/${name}-${theme}-${k}.png`, v)
  }
  await open(`http://127.0.0.1:${PORT}/?lang=fa#${route}`, { w: 360, h: 760, dpr: 1, mobile: true })
  const over = await ev('document.documentElement.scrollWidth - window.innerWidth')
  console.log(name, over > 0 ? `SCROLLS SIDEWAYS by ${over}px at 360` : 'ok at 360')
}
ws.close(); chrome.kill(); server.close(); try { fs.rmSync(profile, { recursive: true, force: true, maxRetries: 5 }) } catch { /* chrome still closing; the temp dir is harmless */ }
process.exit(0)
