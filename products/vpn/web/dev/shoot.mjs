// Screenshots of every page, light and dark, desktop (1280) and phone (390),
// from the fixture server:  node dev/shoot.mjs [outDir] [only]
// Writes webp and prints, per page, the phone's document scrollWidth (390 = no sideways scroll).
import { spawn } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { start } from './fixtures.mjs'

const OUT = process.argv[2] || path.resolve(import.meta.dirname, '../../../../design-review/redesign/shots/vpn')
const ONLY = process.argv[3] || ''
// name:route[:script run after load, to open a dialog]
const PAGES = [
  'dashboard:/', 'panels:/panels', 'panel-form:/panels:document.querySelector(".panel-row button.ghost.icon").click()', 'panel-connect-form:/panels:[...document.querySelectorAll(".panel-row")].find(r=>r.textContent.includes("ترکیه")).querySelector("button.ghost.icon").click()', 'panel-connect-ok:/panels:[...document.querySelectorAll(".panel-row")].find(r=>r.textContent.includes("ترکیه")).querySelector("button.ghost.icon").click();setTimeout(()=>{const set=(el,v)=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,v);el.dispatchEvent(new Event("input",{bubbles:true}))};;[...document.querySelectorAll("dialog button")].find(b=>b.textContent.includes("تست اتصال")).click();setTimeout(()=>document.querySelector(".probe").scrollIntoView({block:"center"}),300)},400)', 'panel-connect-err:/panels:[...document.querySelectorAll(".panel-row")].find(r=>r.textContent.includes("ترکیه")).querySelector("button.ghost.icon").click();setTimeout(()=>{const set=(el,v)=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,v);el.dispatchEvent(new Event("input",{bubbles:true}))};set([...document.querySelectorAll("dialog input")].filter(i=>i.placeholder=="••••••••")[1],"/bad");[...document.querySelectorAll("dialog button")].find(b=>b.textContent.includes("تست اتصال")).click();setTimeout(()=>document.querySelector(".probe").scrollIntoView({block:"center"}),300)},400)',
  'panel-stock:/panels:[...document.querySelectorAll("button")].find(b=>b.textContent.includes("چسباندن")).click()',
  'locations:/locations', 'categories:/categories', 'products:/products', 'product-form:/products:document.querySelector(".list-item button.ghost.icon").click()',
  'users:/users', 'user:/users/90210000:', 'user-adjust:/users/90210000:[...document.querySelectorAll("button")].find(b=>b.textContent.includes("تغییر کیف پول")).click()',
  'services:/services', 'orders:/orders', 'payments:/payments', 'payment-receipt:/payments:document.querySelector(".thumb").click()', 'settings:/settings', 'audit:/audit', 'admins:/admins',
]
// W1 (services power tools): [name, route, script run after load]
const pick = (...i) => i.map((k) => `document.querySelectorAll('.pick input')[${k}].click()`).join(';')
const btn = (text, scope = 'button') => `[...document.querySelectorAll('${scope}')].find(b=>b.textContent.includes('${text}')).click()`
PAGES.push(
  ['w1-services-list', '/services'],
  ['w1-services-ending-soon', '/services', btn('رو به پایان', 'button.chip')],
  ['w1-services-bulk-bar', '/services', pick(0, 2, 3) + ';window.scrollTo(0,0)', true],
  ['w1-bulk-add-days', '/services', pick(0, 1, 2, 3) + ';setTimeout(()=>{' + btn('افزودن روز', '.bulk-actions button') + '},200)', true],
  ['w1-bulk-result', '/services', pick(0, 1, 2, 3) + ';setTimeout(()=>{' + btn('خاموش کردن', '.bulk-actions button') + ';setTimeout(()=>{' + btn('اجرا روی', 'dialog button') + '},600)},200)', true],
  ['w1-service-detail', '/services/5000'],
  ['w1-service-detail-xui', '/services/4998'],
  ['w1-service-action', '/services/4998', btn('افزودن گیگ', '.action-grid button') + ';setTimeout(()=>{const i=document.querySelector("dialog input");Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(i,"10");i.dispatchEvent(new Event("input",{bubbles:true}))},250)', true],
  ['w1-import-preview', '/services', btn('درون‌ریزی', 'button') + ';setTimeout(()=>{' + btn('نمونه', 'dialog button') + ';setTimeout(()=>{' + btn('پیش‌نمایش', 'dialog button') + '},300)},300)', true],
  ['w1-user-grant', '/users/90210000', btn('دادن سرویس', 'button'), true],
)
// W2 (branded subscription page): the admin designer and the service's page link.
PAGES.push(
  ['w2-designer', '/subpage'],
  ['w2-designer-custom', '/subpage', btn('رنگ دلخواه', 'button[role=radio]') + ';setTimeout(()=>window.scrollTo(0,0),300)'],
  ['w2-designer-night-en', '/subpage', btn('شب', 'button[role=radio]') + ';setTimeout(()=>{' + btn('English', 'button.chip') + '},300)'],
  ['w2-service-page-link', '/services/5000'],
)
// W3 (sales screens, members, order queue, broadcast).
const fill = (sel, v) => `{const el=${sel};Object.getOwnPropertyDescriptor(el.constructor.prototype,"value").set.call(el,${JSON.stringify(v)});el.dispatchEvent(new Event("input",{bubbles:true}))}`
const inDialog = (i) => `[...document.querySelectorAll("dialog[open] input:not([type=checkbox])")][${i}]`
PAGES.push(
  ['w3-sales-plans', '/sales/plans'],
  ['w3-sales-templates', '/sales/plans', btn('از قالب', 'button') + ';setTimeout(()=>{' + [3, 4, 5, 6].map((i) => `document.querySelectorAll('dialog[open] .chips button')[${i}].click()`).join(';') + ';' + fill(inDialog(0), '6000') + ';setTimeout(()=>{const b=document.querySelector("dialog[open] .modal-body");b.scrollTop=0},300)},500)', true],
  ['w3-sales-custom', '/sales/custom'],
  ['w3-sales-custom-dirty', '/sales/custom', fill('document.querySelector(".card input[inputmode=numeric]")', '7000'), true],
  ['w3-sales-discounts', '/sales/discounts'],
  ['w3-sales-discount-form', '/sales/discounts', btn('کد تازه', 'button'), true],
  ['w3-sales-trial', '/sales/trial'],
  ['w3-sales-referral', '/sales/referral'],
  ['w3-sales-payment', '/sales/payment'],
  ['w3-broadcast', '/broadcast'],
  ['w3-broadcast-confirm', '/broadcast', btn('توقف', '.bc-actions button') + ';setTimeout(()=>{' + fill('document.querySelector("textarea")', 'فردا همهٔ سرورها به‌روزرسانی می‌شوند.') + ';setTimeout(()=>{' + btn('ارسال به', '.composer-actions button') + '},300)},600)', true],
  ['w3-orders', '/orders'],
  ['w3-members', '/users'],
  ['w3-member', '/users/90217331'],
  ['w3-services-trial', '/services'],
  ['w3-settings', '/settings'],
)
// W4 (security and operations).
PAGES.push(
  ['w4-dashboard-setup', '/'],
  ['w4-admins', '/admins'],
  ['w4-tokens', '/tokens'],
  ['w4-token-form', '/tokens', btn('توکن تازه', 'button'), true],
  ['w4-token-secret', '/tokens', btn('توکن تازه', 'button') + ';setTimeout(()=>{' + fill('document.querySelector("dialog[open] input")', 'سایت من') + ';document.querySelector("dialog[open] .chips button").click();setTimeout(()=>{' + btn('ساختن', 'dialog[open] button') + '},200)},300)', true],
  ['w4-backup', '/backup'],
  ['w4-status', '/status'],
  ['w4-announcement', '/announcement'],
  ['w4-help', '/help'],
  ['w4-help-search', '/help', fill('document.querySelector("input[type=search], .page-stack input")', 'رمز'), true],
  ['w4-settings', '/settings'],
  ['w4-panel-form', '/panels', 'document.querySelector(".panel-row button.ghost.icon").click();setTimeout(()=>document.querySelector("dialog[open] .help-tip:last-of-type").scrollIntoView({block:"center"}),400)', true],
  ['w4-template-spacing', '/sales/plans', btn('از قالب', 'button'), true],
  ['w4-discount-spacing', '/sales/discounts', btn('کد تازه', 'button'), true],
)
// W5 (3x-ui subscription links).
const openTr = '[...document.querySelectorAll(".panel-row")].find(r=>r.textContent.includes("ترکیه")).querySelector("button.ghost.icon").click()'
const probeTr = (path) => openTr + ';setTimeout(()=>{' + (path ? fill('[...document.querySelectorAll("dialog input")].filter(i=>i.placeholder=="••••••••")[1]', path) : '') + btn('تست اتصال', 'dialog button') + ';setTimeout(()=>document.querySelector(".probe").scrollIntoView({block:"center"}),300)},400)'
PAGES.push(
  ['w5-panels-no-link', '/panels'],
  ['w5-probe-found', '/panels', probeTr(''), true],
  ['w5-probe-off', '/panels', probeTr('/off'), true],
  ['w5-backup-stopped', '/backup'],
)
// W6 (domain: a link; no domain: the configs).
PAGES.push(
  ['w6-panels', '/panels'],
  ['w6-probe-domain', '/panels', probeTr(''), true],
  ['w6-probe-ip', '/panels', probeTr('/ip'), true],
  ['w6-probe-off', '/panels', probeTr('/off'), true],
  ['w6-probe-none', '/panels', probeTr('/none'), true],
  ['w6-service', '/services/5000'],
)
// W7 (own domain): where a customer's link comes from, said on the panel form.
// OWN=1 is a bot with its own address; BASE=/bots/vpn1 is served by the main panel.
PAGES.push(['w7-own-domain', '/panels', openTr + ';setTimeout(()=>document.querySelector("dialog[open] .notice:not(.probe .notice)").scrollIntoView({block:"start"}),400)', true])
// W8 (sub groups).
const openSub = 'document.querySelector(".list-item button.ghost.icon").click()'
// each step waits for what it needs, however slow the machine is
const steps = (body) => `(async()=>{const nap=(ms)=>new Promise(r=>setTimeout(r,ms));const get=async(f)=>{for(let i=0;i<150;i++){const e=f();if(e)return e;await nap(200)}};const q=(s)=>get(()=>document.querySelector(s));const top=async(s)=>(await q(s)).scrollIntoView({block:'start'});${body};await nap(600)})()`
const newSub = `(await get(()=>[...document.querySelectorAll('button')].find(b=>b.textContent.includes('ساب تازه')&&!b.disabled))).click()`
const editSub = `(await q('.list-item button.ghost.icon')).click()`
PAGES.push(
  ['w8-subs', '/subs'],
  ['w8-sub-editor', '/subs', openSub, true],
  ['w8-sub-editor-lines', '/subs', openSub + ';setTimeout(()=>{const b=document.querySelector("dialog[open] .modal-body");b.scrollTop=260},300)', true],
  ['w8-sub-editor-end', '/subs', openSub + ';setTimeout(()=>{const b=document.querySelector("dialog[open] .modal-body");b.scrollTop=b.scrollHeight},300)', true],
  ['w8-sub-new', '/subs', btn('ساب تازه', 'button'), true],
  ['w8-service-sub', '/services/5000'],
  ['w8-info-templates', '/subs', steps(newSub + ";(await q('dialog[open] .info-add button')).click();await get(()=>/ali_1234/.test(document.querySelector('.info-ready')?.textContent??''));await top('dialog[open] .info-add')"), true],
  ['w8-info-added', '/subs', steps(newSub + ";(await q('dialog[open] .info-add button')).click();await get(()=>/ali_1234/.test(document.querySelector('.info-ready')?.textContent??''));(await q('dialog[open] .info-all')).click();await get(()=>/ali_1234/.test(document.querySelector('dialog[open] .sub-order')?.textContent??''));await top('dialog[open] .info-add')"), true],
  ['w8-info-preview', '/subs', steps(newSub + ";(await q('dialog[open] .info-add button')).click();await q('.info-edit');const v=()=>document.querySelectorAll('dialog[open] .info-chips button');(await get(()=>v()[1])).click();await nap(200);v()[2].click();await nap(200);const i=document.querySelector('.info-edit input');const set=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set;set.call(i,'📊 مصرف: {DATA_USAGE} از {DATA_LIMIT}');i.dispatchEvent(new Event('input',{bubbles:true}));await get(()=>/GB/.test(document.querySelector('.info-preview strong')?.textContent??''));await top('dialog[open] .info-edit .field')"), true],
  ['w8-info-mixed', '/subs', steps(editSub + ";await top('dialog[open] .info-add')"), true],
  ['w8-info-edit', '/subs', steps(editSub + ";(await q('dialog[open] .sub-order button[aria-expanded]')).click();await get(()=>/ali_1234/.test(document.querySelector('.info-preview strong')?.textContent??''));await top('dialog[open] .sub-order li')"), true],
)
// The public page itself, as a customer opens it (no theme: the look is the owner's choice).
const PUBLIC = []
for (const look of ['light', 'glass', 'night', 'custom']) for (const lang of ['fa', 'en']) PUBLIC.push([`w2-public-${look}-${lang}`, `${look}_${lang}_active`])
PUBLIC.push(['w2-public-expired-fa', 'night_fa_expired'], ['w2-public-limited-en', 'light_en_limited'])
const VIEWS = { d: { w: 1280, h: 800, dpr: 1, mobile: false }, m: { w: 390, h: 844, dpr: 2, mobile: true } }
const PORT = 8413
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const server = await start(PORT)
const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'vpn-shoot-'))
const chrome = spawn('google-chrome', ['--headless=new', '--no-sandbox', '--disable-gpu', '--hide-scrollbars', '--remote-debugging-port=9423', `--user-data-dir=${profile}`, 'about:blank'], { stdio: 'ignore' })
let ws
for (let i = 0; i < 60 && !ws; i++) {
  try { const l = await (await fetch('http://127.0.0.1:9423/json')).json(); const p = l.find((t) => t.type === 'page'); if (p) ws = new WebSocket(p.webSocketDebuggerUrl) } catch { /* chrome is still starting */ }
  await sleep(250)
}
if (ws.readyState !== WebSocket.OPEN) await new Promise((r) => (ws.onopen = r))
let id = 0; const pending = new Map()
ws.onmessage = (e) => { const m = JSON.parse(e.data); pending.get(m.id)?.(m); pending.delete(m.id) }
const send = (method, params = {}) => new Promise((ok) => { const i = ++id; pending.set(i, ok); ws.send(JSON.stringify({ id: i, method, params })) })
const ev = async (expr) => (await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true })).result?.result?.value
const view = (v, h = v.h) => send('Emulation.setDeviceMetricsOverride', { width: v.w, height: h, deviceScaleFactor: v.dpr, mobile: v.mobile })

async function open(url, v, script) {
  await view(v)
  await send('Page.navigate', { url: 'about:blank' }); await sleep(100)
  await send('Page.navigate', { url }); await sleep(1800)
  if (script) { await ev(script); await sleep(script.includes('setTimeout') ? 1600 : 500) }
}
async function shot(file, v, dialog) {
  // a dialog is shown in the viewport, a page at its full height
  for (let k = 0; k < 3 && !dialog; k++) { await view(v, Math.min(4000, Math.max(v.h, await ev('document.documentElement.scrollHeight')))); await sleep(300) }
  fs.writeFileSync(file, Buffer.from((await send('Page.captureScreenshot', { format: 'png' })).result.data, 'base64'))
}

fs.mkdirSync(OUT, { recursive: true })
await send('Page.enable')
const report = []
for (const entry of PAGES) {
  const [name, route, script] = Array.isArray(entry) ? entry :  entry.split(/:(?=\/)|:(?=[^/]*$)/).length > 2 ? [entry.split(':')[0], entry.split(':')[1], entry.split(':').slice(2).join(':')] : entry.split(':')
  if (ONLY && (ONLY.endsWith('*') ? !name.startsWith(ONLY.slice(0, -1)) : name !== ONLY)) continue
  for (const theme of ['light', 'dark']) for (const [k, v] of Object.entries(VIEWS)) {
    await open(`http://127.0.0.1:${PORT}${process.env.BASE || ''}/?theme=${theme}&lang=fa#${route}`, v, script)
    await shot(`${OUT}/${name}-${theme}-${k}.png`, v, Array.isArray(entry) ? !!entry[3] : !!script)
    if (k === 'm') {
      const w = await ev('document.documentElement.scrollWidth')
      report.push(`${name} ${theme} scrollWidth=${w}`)
    }
  }
}
for (const [name, spec] of PUBLIC) {
  if (ONLY && (ONLY.endsWith('*') ? !name.startsWith(ONLY.slice(0, -1)) : name !== ONLY)) continue
  for (const [k, v] of Object.entries(VIEWS)) {
    await open(`http://127.0.0.1:${PORT}/__public/${spec}`, v, '')
    await shot(`${OUT}/${name}-${k}.png`, v, false)
    if (k === 'm') report.push(`${name} scrollWidth=${await ev('document.documentElement.scrollWidth')}`)
  }
}
console.log(report.join('\n'))
ws.close(); chrome.kill(); server.close(); try { fs.rmSync(profile, { recursive: true, force: true, maxRetries: 5 }) } catch { /* chrome still closing; the temp dir is harmless */ }
process.exit(0)
