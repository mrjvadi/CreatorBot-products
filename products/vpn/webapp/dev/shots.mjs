// Screenshots of every page with headless Chrome over its debugging protocol.
//   node dev/shots.mjs <out-dir> [name-filter]
// It also reports sideways scroll, console errors and small tap targets.
import { spawn } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync, mkdirSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { mock } from './mock.mjs'
import { SHOTS } from './pages.mjs'
import { fakeReceipt } from './receipt.mjs'

const out = process.argv[2] ?? join(tmpdir(), 'shots')
const filter = process.argv[3] ?? ''
mkdirSync(out, { recursive: true })
const PORT = 8417
const server = await mock(PORT)
const profile = mkdtempSync(join(tmpdir(), 'chrome-'))
const chrome = spawn('google-chrome', ['--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--hide-scrollbars', '--no-first-run', 'about:blank'])
const wsUrl = await new Promise((ok) => chrome.stderr.on('data', (d) => { const m = /ws:\/\/\S+/.exec(String(d)); if (m) ok(m[0]) }))

const ws = new WebSocket(wsUrl)
await new Promise((ok) => ws.addEventListener('open', ok))
let seq = 0
const waiting = new Map()
let problems = []
ws.addEventListener('message', (e) => {
  const m = JSON.parse(e.data)
  if (m.id) waiting.get(m.id)?.(m)
  else if (m.method === 'Runtime.exceptionThrown') problems.push(m.params.exceptionDetails.exception?.description ?? 'exception')
  else if (m.method === 'Log.entryAdded' && m.params.entry.level === 'error' && !/status of (401|403|404|422|500)/.test(m.params.entry.text)) problems.push(m.params.entry.text)
})
const send = (method, params = {}, sessionId) =>
  new Promise((ok, bad) => {
    const id = ++seq
    waiting.set(id, (m) => (m.error ? bad(new Error(method + ': ' + m.error.message)) : ok(m.result)))
    ws.send(JSON.stringify({ id, method, params, sessionId }))
  })
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms))

const THEMES = {
  light: { bg_color: '#ffffff', secondary_bg_color: '#efeff4', section_bg_color: '#ffffff', text_color: '#000000', hint_color: '#8e8e93', link_color: '#007aff', button_color: '#007aff', button_text_color: '#ffffff' },
  dark: { bg_color: '#17212b', secondary_bg_color: '#0e1621', section_bg_color: '#17212b', text_color: '#f5f5f5', hint_color: '#708499', link_color: '#6ab3f3', button_color: '#5288c1', button_text_color: '#ffffff' },
}
const receipt = join(profile, 'receipt.png')
writeFileSync(receipt, fakeReceipt(300, 420))

async function shot({ name, scn = 'main', steps = [], theme = 'light', width = 390, height = 844, outside = false }) {
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true })
  const cdp = (method, params) => send(method, params, sessionId)
  const run = async (expression) => (await cdp('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })).result.value
  problems = []
  await cdp('Page.enable'); await cdp('Runtime.enable'); await cdp('Log.enable'); await cdp('DOM.enable')
  await cdp('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 2, mobile: true })
  await cdp('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: theme }] })
  const init = new URLSearchParams({ user: JSON.stringify({ id: 1, first_name: 'سارا', language_code: 'fa' }), scn })
  const hash = outside ? '' : '#' + new URLSearchParams({ tgWebAppData: String(init), tgWebAppVersion: '8.0', tgWebAppPlatform: 'android', tgWebAppThemeParams: JSON.stringify(THEMES[theme]) })
  await cdp('Page.navigate', { url: `http://127.0.0.1:${PORT}/app/${hash}` })
  // Waits for the page instead of a fixed time: a busy machine is slow.
  const until = async (expression) => {
    for (let i = 0; i < 80; i++) {
      if (await run(expression)) return true
      await sleep(150)
    }
    return false
  }
  const settled = () => until(`document.querySelector('#root')?.childElementCount > 0 && (${scn === 'slow'} || !document.querySelector('.m-skeleton'))`)
  await settled()
  for (const [verb, arg] of steps) {
    if (verb === 'click') {
      const found = await until(`(() => { const all = [...document.querySelectorAll('button, label, a')].filter((b) => (b.textContent + ' ' + (b.getAttribute('aria-label') ?? '')).includes(${JSON.stringify(arg)}) && !b.disabled); const el = all.at(-1); el?.click(); return !!el })()`)
      if (!found) problems.push(`nothing to click: ${arg}`)
    } else if (verb === 'type') {
      await until("!!document.querySelector('#code')")
      await run("document.querySelector('#code').focus()")
      await cdp('Input.insertText', { text: arg })
    } else if (verb === 'file') {
      await until("!!document.querySelector('input[type=file]')")
      const { root } = await cdp('DOM.getDocument')
      const { nodeId } = await cdp('DOM.querySelector', { nodeId: root.nodeId, selector: 'input[type=file]' })
      await cdp('DOM.setFileInputFiles', { nodeId, files: [receipt] })
    } else if (verb === 'bottom') await run('window.scrollTo(0, 99999)')
    await sleep(300)
    await settled()
  }
  await sleep(400)
  const report = await run(`(() => {
    const scroller = (e) => e.closest('.chips.scroll')
    const wide = document.documentElement.scrollWidth > innerWidth || scrollX !== 0 || [...document.body.querySelectorAll('*')].some((e) => { const r = e.getBoundingClientRect(); return r.width > 1 && !scroller(e) && (r.right > innerWidth + 1 || r.left < -1) })
    const small = [...document.querySelectorAll('button, a, input:not([type=file]):not([type=radio])')].map((e) => [e, e.getBoundingClientRect()]).filter(([, r]) => r.width && (r.height < 43 || r.width < 43)).map(([e, r]) => (e.textContent || e.getAttribute('aria-label') || e.tagName).slice(0, 30) + ' ' + Math.round(r.width) + 'x' + Math.round(r.height))
    return { wide, small }
  })()`)
  const { data } = await cdp('Page.captureScreenshot', {})
  const file = `${name}_${width}_${theme}.png`
  writeFileSync(join(out, file), Buffer.from(data, 'base64'))
  if (report.wide) problems.push('sideways scroll')
  if (report.small.length) problems.push('small targets: ' + report.small.join(' | '))
  console.log(file, problems.length ? '!! ' + problems.join(' ;; ') : 'ok')
  await send('Target.closeTarget', { targetId })
}

try {
  for (const s of SHOTS) if (s.name.includes(filter)) await shot(s)
} finally {
  const gone = new Promise((ok) => chrome.once('exit', ok))
  chrome.kill()
  await gone
  server.close()
  await sleep(300)
  rmSync(profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
}
