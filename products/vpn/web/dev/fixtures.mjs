// A stand-in for the VPN bot's panel API with realistic Persian data, so the
// pages can be opened and screenshotted without Postgres, panels or Telegram.
//   node dev/fixtures.mjs [port]      then open http://127.0.0.1:<port>/?theme=dark&lang=fa#/payments
// It serves the built app (internal/web/dist) and keeps changes in memory.
import http from 'node:http'
import { execFile } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { opsApi } from './ops-fixtures.mjs'
import { salesApi } from './sales-fixtures.mjs'
import { serviceSub, sharedUsed, subsApi } from './subs-fixtures.mjs'

const DIST = process.env.VPN_DIST || path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../internal/web/dist')
const GIB = 1024 ** 3
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
const inDays = (d) => new Date(Date.now() + d * 86400000).toISOString()
const ALL = { panels: true, catalog: true, users: true, payments: true, stats: true, settings: true, admins: true }
const NONE = Object.fromEntries(Object.keys(ALL).map((k) => [k, false]))

const panels = [
  { id: 1, name: 'آلمان ۱ — مرزبان', kind: 'marzban', host: 'de1.vpn-panel.example', inbounds: ['vless', 'trojan'], sub_base_url: 'https://sub.example.ir', enabled: true, health: 'healthy', health_checked_at: ago(1), stock: null },
  { id: 2, name: 'هلند — مرزنشین', kind: 'marzneshin', host: 'nl.vpn-panel.example', inbounds: ['1', '2'], sub_base_url: '', enabled: true, health: 'healthy', health_checked_at: ago(1), stock: null },
  { id: 3, name: 'ترکیه — ثنایی', kind: 'xui', host: 'tr.vpn-panel.example', inbounds: ['3'], sub_base_url: '', enabled: true, health: 'unhealthy', health_error: 'timeout', fail_streak: 4, no_links: true, health_checked_at: ago(2), stock: null },
  { id: 4, name: 'فنلاند — پاسارگاد', kind: 'pasarguard', host: 'fi.vpn-panel.example', inbounds: ['1'], sub_base_url: '', enabled: true, health: 'healthy', health_checked_at: ago(0), stock: null },
  { id: 5, name: 'کانفیگ دستی ویژه', kind: 'manual', host: '', inbounds: [], sub_base_url: '', enabled: true, health: 'healthy', health_checked_at: null, stock: { free: 37, held: 112, retired: 4 } },
].map((p) => ({ health_error: '', fail_streak: 0, insecure_tls: false, no_links: false, has_credentials: p.kind !== 'manual', ...p }))

const locations = [
  { id: 1, label: 'آلمان', sort: 1, visible: true, panel_ids: [1] },
  { id: 2, label: 'هلند', sort: 2, visible: true, panel_ids: [2] },
  { id: 3, label: 'ترکیه', sort: 3, visible: true, panel_ids: [3] },
  { id: 4, label: 'فنلاند', sort: 4, visible: true, panel_ids: [4] },
  { id: 5, label: 'ویژه (دستی)', sort: 9, visible: false, panel_ids: [5] },
]
const categories = [
  { id: 1, title: 'ماهانه', sort: 1, visible: true },
  { id: 2, title: 'نامحدود', sort: 2, visible: true },
  { id: 3, title: 'مخصوص بازی', sort: 3, visible: false },
]
const products = [
  [1, 1, 'پایه ۱۰ گیگ — ۳۰ روزه', 10, 30, 90000, 2],
  [2, 1, 'اقتصادی ۲۰ گیگ — ۳۰ روزه', 20, 30, 140000, 2],
  [3, 1, 'محبوب ۵۰ گیگ — ۳۰ روزه', 50, 30, 260000, 3],
  [4, 1, 'حرفه‌ای ۱۰۰ گیگ — ۳۰ روزه', 100, 30, 420000, 3],
  [5, 2, 'نامحدود ۳۰ روزه', null, 30, 590000, 1],
  [6, 2, 'نامحدود ۹۰ روزه', null, 90, 1490000, 1],
  [7, 1, 'سه‌ماهه ۲۰۰ گیگ', 200, 90, 780000, 3],
  [8, 3, 'گیمینگ ۱۵۰ گیگ — پینگ پایین', 150, 30, 520000, 2],
].map(([id, category_id, title, volume_gb, days, price_minor, user_limit]) => ({
  id, category_id, title, volume_gb, days, price_minor, currency: 'IRT', user_limit, visible: id !== 8, sort: id,
  location_ids: id === 8 ? [1, 4] : [1, 2, 3, 4],
}))

const names = ['sina_dev', 'maryam.k', 'reza_1370', 'niloofar', 'amir_h', 'sepideh', 'kian', 'zahra_m', 'behnam', 'parisa_r', 'mehdi_t', 'azadeh', 'ali_rezaei', 'hana']
const users = names.map((username, i) => ({ telegram_id: 90210000 + i * 7331, username, joined_at: ago(60 * 24 * (3 + i * 9)), blocked: i === 9, last_seen_at: i === 12 ? null : ago(7 + i * i * 95), bot_blocked: i === 7,
  invited_by: [0, 90210000, 90210000, 0, 90217331, 0][i % 6], inviter_name: ['', 'sina_dev', 'sina_dev', '', 'maryam.k', ''][i % 6], service_count: [3, 1, 2, 1, 5, 1, 2, 1, 1, 0, 2, 1, 4, 1][i] }))

const statuses = ['active', 'active', 'active', 'limited', 'active', 'expired', 'active', 'on_hold', 'active', 'disabled']
const trialRow = (s, i) => (i === 1 || i === 7 ? { ...s, trial: true, product_title: 'تست رایگان', price_minor: 0, volume_bytes: GIB / 2, used_bytes: GIB / 8 } : { ...s, trial: false })
const services = Array.from({ length: 24 }, (_, i) => {
  const p = products[i % 7], u = users[i % users.length], st = statuses[i % statuses.length]
  const total = (p.volume_gb ?? 0) * GIB
  const used = st === 'limited' ? total : st === 'on_hold' ? 0 : Math.round(total * (0.12 + ((i * 17) % 80) / 100)) || Math.round(((i * 13) % 140) * GIB)
  return {
    id: 5000 - i, user_id: u.telegram_id, user_name: u.username, product_title: p.title, price_minor: p.price_minor, currency: 'IRT', panel_id: (i % 4) + 1,
    location: locations[i % 4].label, username: `vpn_${(31337 + i * 7919).toString(36)}`, status: st, volume_bytes: total, used_bytes: used,
    expires_at: st === 'expired' ? ago(60 * 24 * (2 + i % 5)) : inDays(i % 6 === 2 ? 2 : 3 + ((i * 5) % 40)), synced_at: ago(4), created_at: ago(60 * 24 * (5 + i)),
    note: [ 'دوست علی؛ تخفیف داده شد', '', '', 'تمدید دستی شب عید', '', '', '', 'مشتری ویژه', '', '' ][i % 10], device_limit: (i % 4) === 2 ? 2 : null,
    online_at: st === 'on_hold' || i % 7 === 6 ? null : ago([1, 3, 45, 200, 60 * 30, 2][i % 6]), online: st === 'active' && [1, 3].includes([1, 3, 45, 200, 60 * 30, 2][i % 6]) && i % 7 !== 6,
  }
}).map(trialRow)
const svcCaps = {
  marzban: { online: true, last_seen: true, connected_ips: false, clear_ips: false, device_limit: false, on_hold: true, revoke_sub: true },
  marzneshin: { online: true, last_seen: true, connected_ips: false, clear_ips: false, device_limit: false, on_hold: true, revoke_sub: true },
  pasarguard: { online: true, last_seen: true, connected_ips: false, clear_ips: false, device_limit: false, on_hold: true, revoke_sub: true },
  xui: { online: true, last_seen: true, connected_ips: true, clear_ips: true, device_limit: true, on_hold: true, revoke_sub: false },
}
const noCaps = Object.fromEntries(Object.keys(svcCaps.xui).map((k) => [k, false]))
const svcPanels = () => panels.map((p) => ({ id: p.id, name: p.name, kind: p.kind, caps: svcCaps[p.kind] ?? noCaps }))
const stateOf = (x) => {
  const left = x.expires_at ? (new Date(x.expires_at) - Date.now()) / 86400000 : null
  return {
    '': x.status !== 'removed', active: x.status === 'active', expired: x.status === 'expired', disabled: x.status === 'disabled', on_hold: x.status === 'on_hold',
    out_of_data: x.status === 'limited' || (x.volume_bytes > 0 && x.used_bytes >= x.volume_bytes),
    ending_soon: x.status === 'active' && ((left !== null && left > 0 && left <= 3) || (x.volume_bytes > 0 && x.used_bytes < x.volume_bytes && x.used_bytes / x.volume_bytes >= 0.8)),
    online: x.online, never_connected: x.used_bytes === 0 && !x.online_at, removed: x.status === 'removed',
  }
}
const subLink = (x) => `https://sub.example.ir/sub/${x.username}-${(x.id * 7919).toString(36)}`
const history = new Map()
const note = (id, action, detail = {}) => { history.set(id, [{ id: seq + history.size + 1, at: ago(0), actor: 111222333, action, target: `service:${id}`, detail }, ...(history.get(id) ?? [])]) }
const sampleActivity = (x) => [
  { id: 1, at: ago(60 * 5), actor: 111222333, action: 'service.add_gb', target: `service:${x.id}`, detail: { gb: 10, user: x.user_id } },
  { id: 2, at: ago(60 * 24 * 3), actor: 444555666, action: 'service.reset_usage', target: `service:${x.id}`, detail: { user: x.user_id } },
  { id: 3, at: ago(60 * 24 * 9), actor: 111222333, action: 'service.add_days', target: `service:${x.id}`, detail: { days: 7, user: x.user_id } },
]
const qrSvg = (seed) => {
  let r = seed * 2654435761 % 4294967296
  const cell = (i, j) => { const f = (i < 7 && j < 7) || (i < 7 && j > 17) || (i > 17 && j < 7); if (f) return !(i % 6 === 0 || j % 6 === 0 || (i > 1 && i < 5 && j > 1 && j < 5) ) || (i % 6 === 0 && j % 6 === 0) || ((i < 7 ? i : i - 18) % 6 === 0) || ((j < 7 ? j : j - 18) % 6 === 0) || ((i % 18 > 1 && i % 18 < 5) && (j % 18 > 1 && j % 18 < 5)); r = (r * 1103515245 + 12345 + i * 31 + j) % 2147483648; return r % 3 === 0 }
  let d = ''
  for (let i = 0; i < 25; i++) for (let j = 0; j < 25; j++) if (cell(i, j)) d += `<rect x="${j * 4 + 4}" y="${i * 4 + 4}" width="4" height="4"/>`
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 108 108" shape-rendering="crispEdges"><rect width="108" height="108" fill="#fff"/><g fill="#111">${d}</g></svg>`
}

const kinds = ['buy', 'renew', 'buy', 'topup', 'extra_volume', 'buy', 'extra_days', 'buy', 'move', 'renew']
const orderStatus = ['fulfilled', 'fulfilled', 'fulfilled', 'fulfilled', 'fulfilled', 'pending', 'fulfilled', 'refunded', 'fulfilled', 'failed']
const orders = Array.from({ length: 26 }, (_, i) => {
  const u = users[(i * 3) % users.length], p = products[i % 7], kind = kinds[i % kinds.length]
  return {
    id: 8200 - i, user_id: u.telegram_id, user_name: u.username, kind, status: orderStatus[i % orderStatus.length], amount_minor: kind === 'topup' ? 200000 : kind === 'extra_days' ? 70000 : p.price_minor,
    currency: 'IRT', product: kind === 'topup' ? '' : p.title, service_id: 5000 - i,
    ...(i % 5 === 0 && kind !== 'topup' ? { discount_code: 'YALDA30', discount_minor: Math.round(p.price_minor * 0.3), base_minor: p.price_minor, amount_minor: p.price_minor - Math.round(p.price_minor * 0.3) } : { discount_code: '', discount_minor: 0, base_minor: p.price_minor }), fail_reason: orderStatus[i % 10] === 'failed' ? 'panel_unavailable' : '', created_at: ago(35 * (i + 1)),
  }
})

const payments = [
  [7001, 'card', 'pending', 260000, 'buy', 0, true], [7002, 'card', 'pending', 590000, 'buy', 1, true], [7003, 'card', 'pending', 200000, 'topup', 2, true],
  [7004, 'stars', 'approved', 140000, 'buy', 3, false], [7005, 'card', 'approved', 420000, 'renew', 4, true], [7006, 'wallet', 'approved', 90000, 'buy', 5, false],
  [7007, 'card', 'rejected', 150000, 'topup', 6, true], [7008, 'card', 'approved', 1490000, 'buy', 7, true],
].map(([id, method, status, amount_minor, order_kind, ui, has_receipt], i) => ({
  id, code: ['K7M2QX', '9FTB4H', 'WZ3NLD', 'P8CV6R', 'G2YJ5S', 'M4XK9E', 'TB7H3U', 'R6DQ2N'][i], order_id: 8200 - i, user_id: users[ui].telegram_id, user_name: users[ui].username, order_kind, method, status, amount_minor, currency: 'IRT', stars: method === 'stars' ? 95 : 0,
  has_receipt, decided_by: status === 'pending' ? 0 : 111222333, decided_at: status === 'pending' ? null : ago(60 * (i + 2)), created_at: ago(18 * (i + 1) + 5),
}))

const settingItems = [
  ['username_pattern', 'الگوی نام کاربری روی پنل (باید شامل {rand} باشد؛ {tg} آیدی تلگرام)', 'vpn_{rand}', 0, 0, false],
  ['reminder_days', 'یادآوری چند روز پیش از پایان اشتراک', '3', 1, 30, true],
  ['reminder_percent', 'یادآوری در چه درصدی از مصرف حجم', '85', 50, 99, true],
  ['grace_days', 'حذف سرویس منقضی‌شده پس از چند روز مهلت', '3', 0, 90, true],
  ['card_number', 'شمارهٔ کارت برای کارت‌به‌کارت (خالی = غیرفعال)', '', 0, 0, false, true],
  ['card_holder', 'نام صاحب کارت', '', 0, 0, false, true],
  ['stars_rate', 'هر ستارهٔ تلگرام معادل چند واحد پول (۰ = پرداخت با ستاره غیرفعال)', '0', 0, 1e12, true],
  ['min_topup', 'کمترین مبلغ شارژ کیف پول', '0', 0, 1e12, true],
  ['extra_gb_price', 'قیمت هر گیگابایت حجم اضافه (۰ = فروخته نمی‌شود)', '0', 0, 1e12, true],
  ['extra_day_price', 'قیمت هر روز تمدید اضافه (۰ = فروخته نمی‌شود)', '0', 0, 1e12, true],
  ['move_fee', 'هزینهٔ تغییر لوکیشن سرویس (۰ = رایگان)', '0', 0, 1e12, true],
  ['welcome_text', 'متن خوش‌آمدگویی /start', '', 0, 0, false, true],
  ['support_text', 'متن بخش پشتیبانی', '', 0, 0, false, true],
  ['faq_text', 'متن بخش راهنما و سؤالات پرتکرار', '', 0, 0, false, true],
].map(([key, fa, def, min, max, number, text]) => ({ key, fa, default: def, ...(number ? { min, max } : {}), number, ...(text ? { text: true } : {}) }))
const settingValues = {
  card_number: '6037997412345678', card_holder: 'جواد احمدی', stars_rate: '1800', min_topup: '50000', extra_gb_price: '9000', extra_day_price: '3500', move_fee: '20000',
  welcome_text: 'سلام! به فروشگاه ما خوش آمدید 🌐\nاینجا می‌توانید سرویس‌های پرسرعت و پایدار تهیه کنید.\nبرای شروع «خرید سرویس» را بزنید.',
  support_text: 'پشتیبانی هر روز از ۹ صبح تا ۱۲ شب پاسخگوی شماست: @shop_support',
  faq_text: 'سرویس با چند دستگاه کار می‌کند؟ بسته به محصول.\nبرای تمدید از «سرویس‌های من» اقدام کنید.',
}
const settingList = () => settingItems.map((s) => ({ ...s, value: settingValues[s.key] ?? '' }))

const audit = [
  ['payment.approve', '7005', { amount: 420000, currency: 'IRT', user: users[4].telegram_id }], ['wallet.adjust', String(users[2].telegram_id), { currency: 'IRT', delta: 50000, note: 'جبران قطعی ۲ روزهٔ سرویس' }],
  ['product.update', 'product:3', { title: products[2].title, price_minor: 260000, currency: 'IRT', visible: true }], ['stock.import', 'panel:5', { added: 40, duplicates: 2 }],
  ['panel.update', 'panel:3', { name: 'ترکیه — ثنایی', enabled: true, credentials_changed: true }], ['user.block', String(users[9].telegram_id), { blocked: true }],
  ['settings.update', 'settings', { keys: ['card_holder', 'card_number', 'min_topup'] }], ['location.update', 'location:5', { label: 'ویژه (دستی)', visible: false }],
  ['payment.reject', '7007', { amount: 150000, currency: 'IRT', user: users[6].telegram_id }], ['admin.add', 'admin:444555666', null],
  ['category.create', 'category:3', { title: 'مخصوص بازی' }], ['panel.create', 'panel:4', { name: 'فنلاند — پاسارگاد', kind: 'pasarguard' }],
].map(([action, target, detail], i) => ({ id: 900 - i, at: ago(47 * (i + 1)), actor: i % 4 === 3 ? 444555666 : 111222333, action, target, detail }))

const admins = [
  { telegram_id: 111222333, owner: true, perms: ALL },
  { telegram_id: 444555666, owner: false, perms: { ...NONE, users: true, payments: true, stats: true } },
  { telegram_id: 777888999, owner: false, perms: { ...NONE, stats: true, read_only: true } },
]

const json = (res, v, code = 200) => { res.writeHead(code, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' }); res.end(JSON.stringify(v)) }
const fail = (res, code, error, field) => json(res, { error, code: 'invalid', ...(field ? { field } : {}) }, code)
const body = (req) => new Promise((ok) => { let s = ''; req.on('data', (c) => (s += c)); req.on('end', () => ok(s ? JSON.parse(s) : {})) })
let seq = 100
const receipt = (id) => `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="640" viewBox="0 0 480 640"><rect width="480" height="640" fill="#f4f7fb"/><rect x="24" y="24" width="432" height="592" rx="20" fill="#fff"/><rect x="24" y="24" width="432" height="96" rx="20" fill="#1d63ed"/><text x="240" y="82" text-anchor="middle" font-family="sans-serif" font-size="26" fill="#fff">انتقال موفق</text><g font-family="sans-serif" font-size="20" fill="#223" text-anchor="end"><text x="440" y="190">مبلغ: ${(payments.find((p) => p.id === id)?.amount_minor ?? 0).toLocaleString('fa-IR')} تومان</text><text x="440" y="240">از کارت: ۶۲۱۹-۸۶۱۰-****-۴۴۱۲</text><text x="440" y="290">به کارت: ۶۰۳۷-۹۹۷۴-****-۵۶۷۸</text><text x="440" y="340">شمارهٔ پیگیری: ${(918273645 + id).toLocaleString('fa-IR', { useGrouping: false })}</text></g></svg>`

function summary() {
  return {
    services: { active: 412, limited: 18, expired: 63, disabled: 9, on_hold: 4, removed: 120 },
    waiting_receipts: payments.filter((p) => p.status === 'pending' && p.has_receipt).length,
    sales_today: { IRT: 8450000 }, sales_7d: { IRT: 61300000 }, wallet_held: { IRT: 12730000 },
  }
}

const page = (list, u, key = 'id', limit = 50) => {
  const before = u.searchParams.get('before')
  const items = list.filter((x) => !before || x[key] < Number(before)).slice(0, limit)
  return { items, next: items.length === limit ? items.at(-1)[key] : null }
}

// The subscription page designer: the preview is drawn by the real Go renderer
// (internal/subpage/devrender, built to $DEVRENDER), so screenshots show what customers get.
const DEVRENDER = process.env.DEVRENDER || ''
const LOGO = 'data:image/svg+xml;base64,' + Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="16" fill="#0ea5a4"/><path d="M14 40c6-18 30-18 36 0M22 46c4-10 16-10 20 0" stroke="#fff" stroke-width="5" fill="none" stroke-linecap="round"/><circle cx="32" cy="48" r="3.5" fill="#fff"/></svg>').toString('base64')
const pageState = { style: { brand: 'ایران‌نت', look: 'glass', accent: '', background: '', foreground: '', support_url: 'https://t.me/irannet_support' }, has_logo: true }
const pageInfo = () => ({ ...pageState, looks: ['light', 'glass', 'night', 'custom'], enabled: process.env.PAGE_OFF ? false : true, public_url: 'https://vpn.example.com', max_logo_bytes: 307200, apps: ['v2rayNG', 'Hiddify', 'Happ', 'Streisand', 'FlClash / Clash Verge', 'Shadowrocket'] })
const render = (req) => new Promise((ok, bad) => {
  const c = execFile(DEVRENDER, [], { maxBuffer: 1 << 22 }, (e, out) => (e ? bad(e) : ok(out)))
  c.stdin.end(JSON.stringify(req))
})
const SAMPLE = { active: [19327352832, 53687091200, 18], limited: [53687091200, 53687091200, 9], expired: [41875931136, 53687091200, -3] }
export const renderPage = (style, lang, status, preview = true) => {
  const [used, volume, days] = SAMPLE[status] ?? SAMPLE.active
  return render({ style, lang, status, preview, logo: pageState.has_logo ? LOGO : '', used, volume, days })
}

async function api(req, res, p, u) {
  let m
  const get = req.method === 'GET'
  if (p === '/api/me') return json(res, { telegram_id: 111222333, owner: true, perms: ALL, instance: 'vpn1', bot_username: 'iranvpn_shop_bot', bot_lang: 'fa' })
  if (p === '/api/lang') return json(res, { lang: 'fa', allowed: ['fa', 'en'], languages: [{ code: 'fa', name: 'فارسی', dir: 'rtl' }, { code: 'en', name: 'English', dir: 'ltr' }] })
  if (p === '/api/summary') return json(res, summary())
  if (p === '/api/panels/test') {
    const b = await body(req)
    const xui = [{ id: 3, remark: 'main-vless', protocol: 'vless', port: 443, enable: true, clients: 38 }, { id: 5, remark: 'trojan-backup', protocol: 'trojan', port: 8443, enable: true, clients: 4 }, { id: 7, remark: 'old', protocol: 'vmess', port: 2096, enable: false, clients: 0 }]
    if (b.web_base_path === '/bad') return json(res, { code: 'bad_path', message: 'سرور جواب می‌دهد ولی مسیر وب پنل درست نیست. مسیر محرمانهٔ پنل را در «مسیر وب» بنویسید.', inbounds: [] })
    const sub = b.web_base_path === '/off' ? { sub_state: 'off', configs: true } : b.web_base_path === '/none' ? { sub_state: 'off' }
      : b.web_base_path === '/ip' ? { sub_state: 'ok', sub_url: 'http://203.0.113.9:2096/sub', configs: true }
      : { sub_state: 'ok', sub_url: 'https://tr.vpn-panel.example:2096/sub', sub_domain: true, configs: true }
    return json(res, { code: 'ok', message: 'اتصال برقرار شد.', inbounds: xui, ...sub })
  }
  if (p === '/api/panels' && get) {
    // OWN=1: the bot has its own address and serves the page there.
    const own = process.env.OWN ? { public_url: 'https://demo.example.org', page_on: true, page_off: false } : { public_url: '', page_on: false, page_off: false }
    return json(res, { items: panels, ...own })
  }
  if (p === '/api/panels') { const b = await body(req); const x = { id: ++seq, health: 'unknown', health_error: '', fail_streak: 0, health_checked_at: null, host: 'new.example', has_credentials: b.kind !== 'manual', stock: null, insecure_tls: b.insecure_tls, ...b }; panels.push(x); return json(res, { panel: x }, 201) }
  if ((m = p.match(/^\/api\/panels\/(\d+)\/stock$/))) { const lines = (await body(req)).text.split('\n').filter(Boolean); const x = panels.find((q) => String(q.id) === m[1]); x.stock.free += lines.length; return json(res, { added: lines.length, duplicates: 0, skipped: 0, stock: x.stock }) }
  if ((m = p.match(/^\/api\/panels\/(\d+)$/))) {
    const i = panels.findIndex((q) => String(q.id) === m[1])
    if (req.method === 'DELETE') { panels.splice(i, 1); return json(res, { ok: true }) }
    const b = await body(req); delete b.base_url; delete b.username; delete b.password; delete b.token
    Object.assign(panels[i], b); return json(res, { panel: panels[i] })
  }
  const crud = (name, list, key) => {
    if (p === `/api/${name}` && get) return json(res, { items: list })
    if (p === `/api/${name}`) return body(req).then((b) => { if (!(b[key] || '').trim()) return fail(res, 400, 'نام را وارد کنید.', key); const x = { id: ++seq, ...b }; list.push(x); json(res, { [key === 'label' ? 'location' : key === 'title' && name === 'categories' ? 'category' : 'product']: x }, 201) })
    const mm = p.match(new RegExp(`^/api/${name}/(\\d+)$`))
    if (!mm) return null
    const i = list.findIndex((q) => String(q.id) === mm[1])
    if (req.method === 'DELETE') { list.splice(i, 1); return json(res, { ok: true }) }
    return body(req).then((b) => { Object.assign(list[i], b); json(res, { [key === 'label' ? 'location' : name === 'categories' ? 'category' : 'product']: list[i] }) })
  }
  if (p.startsWith('/api/locations')) return crud('locations', locations, 'label')
  if (p.startsWith('/api/categories')) return crud('categories', categories, 'title')
  if (p.startsWith('/api/products')) return crud('products', products, 'title')
  if (p === '/api/users') { const q = (u.searchParams.get('q') || '').toLowerCase(); return json(res, { items: users.filter((x) => !q || x.username.includes(q) || String(x.telegram_id).includes(q)), next: null }) }
  if ((m = p.match(/^\/api\/users\/(\d+)$/))) {
    const user = users.find((x) => String(x.telegram_id) === m[1])
    if (!user) return json(res, { error: 'مورد پیدا نشد.', code: 'not_found' }, 404)
    const ledger = [
      [48000, 'referral_reward', '', 0], [-12000, 'referral_reversal', '', 0], [200000, 'topup', 'شارژ کارت‌به‌کارت', 0], [-260000, 'purchase', '', 460000], [260000, 'refund', '', 200000], [50000, 'admin_adjust', 'جبران قطعی ۲ روزهٔ سرویس', 0],
    ].reduce((acc, [delta, reason, note], i) => { const prev = acc.at(-1)?.balance_after ?? 60000; return [...acc, { id: 40 - i, currency: 'IRT', delta, balance_after: Math.max(0, prev + delta), reason, actor: reason === 'admin_adjust' ? 111222333 : 0, note, at: ago(60 * 24 * (i * 3 + 1)) }] }, []).reverse()
    return json(res, { user, balances: user.service_count ? { IRT: 85000 + user.service_count * 12500 } : {}, ledger, services: services.slice(0, user.service_count).map((s) => ({ ...s, user_id: user.telegram_id, user_name: user.username })) })
  }
  if (/^\/api\/users\/\d+\/services$/.test(p)) return json(res, { service: services[0], created: true }, 200)
  if (/^\/api\/users\/\d+\/wallet$/.test(p)) { const b = await body(req); if (!b.note?.trim()) return fail(res, 400, 'دلیل اصلاح را بنویسید.', 'note'); return json(res, { ledger_id: ++seq, balance: 123000 }) }
  if (/^\/api\/users\/\d+\/blocked$/.test(p)) { const b = await body(req); return json(res, { blocked: b.blocked }) }
  if (p === '/api/services' && get) {
    const st = u.searchParams.get('state') || '', qq = (u.searchParams.get('q') || '').toLowerCase().replace(/^@/, ''), sort = u.searchParams.get('sort') || 'newest'
    const pn = Number(u.searchParams.get('panel') || 0), pg = Math.max(1, Number(u.searchParams.get('page') || 1)), per = Number(u.searchParams.get('per') || 25)
    const match = (x) => stateOf(x)[st] && (!pn || x.panel_id === pn) && (!qq || [x.username, x.user_name, x.note, String(x.id), String(x.user_id)].some((v) => String(v).toLowerCase().includes(qq)))
    const by = { newest: (a, b) => b.id - a.id, oldest: (a, b) => a.id - b.id, expiry: (a, b) => (a.expires_at ? new Date(a.expires_at) : 9e15) - (b.expires_at ? new Date(b.expires_at) : 9e15), usage: (a, b) => b.used_bytes / (b.volume_bytes || 1e18) - a.used_bytes / (a.volume_bytes || 1e18), name: (a, b) => a.username.localeCompare(b.username), seen: (a, b) => (b.online_at ? new Date(b.online_at) : 0) - (a.online_at ? new Date(a.online_at) : 0) }[sort]
    const all = services.filter(match).sort(by)
    const out = { items: all.slice((pg - 1) * per, pg * per), total: all.length, page: pg, per, panels: svcPanels() }
    if (u.searchParams.get('counts') === '1') out.counts = Object.fromEntries(['', 'active', 'expired', 'out_of_data', 'ending_soon', 'disabled', 'online', 'never_connected'].map((k) => [k || 'all', services.filter((x) => stateOf(x)[k]).length]))
    return json(res, out)
  }
  if (p === '/api/services/export') return (res.writeHead(200, { 'Content-Type': 'text/csv' }), res.end('username,telegram_id,panel_id\n'))
  if (p === '/api/services/import') {
    const b = await body(req)
    if (!b.text?.trim() || !/username/.test(b.text) && b.format === 'csv') return json(res, { error: 'فایل خوانا نیست یا ستون‌های لازم را ندارد (username، telegram_id، panel_id).', code: 'bad_file' }, 400)
    const rows = [
      ['old_user_1', 123456789, 1, 20, '2027-01-31T00:00:00Z', 'از فروشگاه قبلی', 'create'], ['old_user_2', 223456789, 2, 50, null, '', 'adopt'], ['vpn_1c2zz', 323456789, 3, 10, null, '', 'already_managed'],
      ['Bad Name!', 423456789, 1, 5, null, '', 'bad_username'], ['old_user_3', 523456789, 4, 30, '2027-02-15T00:00:00Z', 'خرید حضوری', 'create'], ['old_user_3', 623456789, 4, 30, null, '', 'duplicate_in_file'],
      ['old_user_5', 723456789, 9, 5, null, '', 'bad_panel'],
    ].map(([username, telegram_id, panel_id, volume_gb, expires_at, note, action], i) => ({ line: i + 2, username, telegram_id, panel_id, volume_gb, expires_at, note, action, ok: action === 'create' || action === 'adopt' }))
    const ok = rows.filter((r) => r.ok).length
    if (b.apply) return json(res, { rows: rows.map((r) => ({ ...r, applied: r.ok })), summary: { create: 2, adopt: 1, refused: 4 }, applied: ok, failed: 0 })
    return json(res, { rows, summary: { create: 2, adopt: 1, refused: 4 } })
  }
  if (p === '/api/services/bulk') {
    const b = await body(req)
    const pool = b.ids ? services.filter((x) => b.ids.includes(x.id)) : services.filter((x) => stateOf(x)[b.match.state ?? ''])
    if (b.dry_run) return json(res, { count: pool.length, more: false, sample: pool.slice(0, 5).map((x) => x.username) })
    const items = pool.map((x, i) => i === 2 ? { id: x.id, name: x.username, ok: false, changed: false, code: 'panel_unavailable', message: 'پنل پاسخ نمی‌دهد؛ بعداً دوباره امتحان کنید.' } : i === 3 ? { id: x.id, name: x.username, ok: true, changed: false, code: 'unchanged', message: 'بدون تغییر: این کار قبلاً انجام شده است.' } : { id: x.id, name: x.username, ok: true, changed: true, code: '', message: '' })
    return json(res, { total: pool.length, done: items.filter((x) => x.changed).length, skipped: items.filter((x) => x.code === 'unchanged').length, failed: items.filter((x) => !x.ok).length, more: false, items })
  }
  if (/^\/api\/services\/\d+\/sub$/.test(p)) return void await subsApi(req.method, p, (v, code) => (json(res, v, code), true), () => body(req))
  if ((m = p.match(/^\/api\/services\/(\d+)\/qr$/))) { res.writeHead(200, { 'Content-Type': 'image/svg+xml' }); return res.end(qrSvg(Number(m[1]))) }
  if ((m = p.match(/^\/api\/services\/(\d+)\/action$/))) {
    const x = services.find((q) => String(q.id) === m[1]), b = await body(req)
    if (!x) return json(res, { error: 'مورد پیدا نشد.', code: 'not_found' }, 404)
    if (b.type === 'add_gb') x.volume_bytes += b.gb * GIB
    if (b.type === 'add_days' && x.expires_at) x.expires_at = new Date(new Date(x.expires_at).getTime() + b.days * 86400000).toISOString()
    if (b.type === 'reset_usage') x.used_bytes = 0
    if (b.type === 'disable') x.status = 'disabled'
    if (b.type === 'enable') x.status = 'active'
    if (b.type === 'note') x.note = b.note
    if (b.type === 'delete') x.status = 'removed'
    note(x.id, 'service.' + b.type, { gb: b.gb, days: b.days })
    return json(res, { result: { id: x.id, name: x.username, ok: true, changed: true, code: '', message: '' }, service: x })
  }
  if ((m = p.match(/^\/api\/services\/(\d+)$/))) {
    const x = services.find((q) => String(q.id) === m[1])
    if (!x) return json(res, { error: 'مورد پیدا نشد.', code: 'not_found' }, 404)
    const pv = svcPanels().find((q) => q.id === x.panel_id)
    const live = { ok: true, code: '', status: x.status, used_bytes: x.used_bytes, online_at: x.online_at, online: x.online, ips: pv.caps.connected_ips && x.online ? ['192.0.2.10', '192.0.2.11'] : [], device_limit: x.device_limit ?? 0 }
    const cfgs = process.env.NO_DOMAIN ? ['vless://6f1c2a4e-9b1d-4c7e-a0f3-2d5b8e1a7c94@203.0.113.9:443?type=ws&security=none&path=%2Fvpn#DE-1', 'trojan://k2Hf9sQ1vXb7@203.0.113.9:8443?security=tls&type=grpc&serviceName=gr#DE-2'] : []
    return json(res, { service: x, configs: cfgs, sub_url: cfgs.length ? '' : subLink(x), page_url: cfgs.length ? '' : 'https://vpn.example.com/s/Qm3xV9tK2pLr8WaYh5NcD7sEfJb4TzUg', has_qr: true, panel: pv, activity: [...(history.get(x.id) ?? []), ...sampleActivity(x)], revoked_at: x.id % 3 === 0 ? ago(60 * 24 * 4) : null,
      ...(x.id === 5000 ? { service: { ...x, used_bytes: sharedUsed() }, live: null, sub: serviceSub() } : { live }) })
  }
  if (p === '/api/subpage' && get) return json(res, pageInfo())
  if (p === '/api/subpage' && req.method === 'PUT') { pageState.style = await body(req); return json(res, pageInfo()) }
  if (p === '/api/subpage/logo' && get) { res.writeHead(200, { 'Content-Type': 'image/svg+xml' }); return res.end(Buffer.from(LOGO.split(',')[1], 'base64')) }
  if (p === '/api/subpage/logo' && req.method === 'PUT') { pageState.has_logo = true; return json(res, pageInfo()) }
  if (p === '/api/subpage/logo') { pageState.has_logo = false; return json(res, pageInfo()) }
  if (p === '/api/subpage/preview') { const b = await body(req); return json(res, { html: (await renderPage({ brand: b.brand, look: b.look, accent: b.accent, background: b.background, foreground: b.foreground, support_url: b.support_url }, b.lang, b.status)).toString() }) }
  if ((m = p.match(/^\/api\/services\/(\d+)\/page-qr$/))) { res.writeHead(200, { 'Content-Type': 'image/svg+xml' }); return res.end(qrSvg(Number(m[1]) + 7)) }
  if ((m = p.match(/^\/api\/services\/(\d+)\/page-token$/))) return json(res, { page_url: 'https://vpn.example.com/s/' + 'Zk3'.repeat(11).slice(0, 32) })
  if (p === '/api/orders' && u.searchParams.get('queue') === '1') return json(res, { items: orders.filter((x) => x.status === 'pending' || x.status === 'paid').slice(0, 3).reverse(), next: null })
  if (await subsApi(req.method, p, (v, code) => (json(res, v, code), true), () => body(req)) !== false) return
  if (await opsApi(req.method, p, (v, code) => (json(res, v, code), true), () => body(req)) !== false) return
  if (await salesApi(req, p, u, (v, code) => (json(res, v, code), true), () => body(req)) !== false) return
  if (p === '/api/orders') { const s = u.searchParams.get('status'); return json(res, page(orders.filter((x) => !s || x.status === s), u)) }
  if (p === '/api/payments') {
    const s = u.searchParams.get('status'), r = u.searchParams.get('receipt') === '1', code = (u.searchParams.get('code') ?? '').toUpperCase()
    const r2 = page(payments.filter((x) => (!s || x.status === s) && (!r || x.has_receipt) && (!code || x.code === code)), u, 'id', 30)
    return json(res, { ...r2, waiting: payments.filter((x) => x.status === 'pending' && x.has_receipt).length })
  }
  if ((m = p.match(/^\/api\/payments\/(\d+)\/receipt$/))) { res.writeHead(200, { 'Content-Type': 'image/svg+xml' }); return res.end(receipt(Number(m[1]))) }
  if ((m = p.match(/^\/api\/payments\/(\d+)\/(approve|reject)$/))) { const x = payments.find((q) => String(q.id) === m[1]); x.status = m[2] === 'approve' ? 'approved' : 'rejected'; x.decided_by = 111222333; x.decided_at = ago(0); return json(res, { payment: x, changed: true }) }
  if (p === '/api/settings' && get) return json(res, { items: settingList() })
  if (p === '/api/settings') { Object.assign(settingValues, (await body(req)).values); return json(res, { items: settingList() }) }
  if (p === '/api/audit') return json(res, { items: audit })
  if (p === '/api/admins' && get) return json(res, { items: admins })
  if (p === '/api/admins') { const b = await body(req); const a = { telegram_id: b.telegram_id, owner: false, perms: b.perms }; admins.push(a); return json(res, { admin: a }, 201) }
  if ((m = p.match(/^\/api\/admins\/(\d+)$/))) {
    const i = admins.findIndex((a) => String(a.telegram_id) === m[1])
    if (req.method === 'DELETE') { admins.splice(i, 1); return json(res, { ok: true }) }
    Object.assign(admins[i].perms, (await body(req)).perms)
    return json(res, { admin: admins[i] })
  }
  return json(res, { error: 'مورد پیدا نشد.', code: 'not_found' }, 404)
}

const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2' }

export function start(port) {
  const server = http.createServer(async (req, res) => {
    const u = new URL(req.url, 'http://x')
    // /bots/<instance>/ is how the main panel serves this app.
    const p = u.pathname.replace(/^\/bots\/[^/]+(?=\/)/, '')
    if (p.startsWith('/api/')) return api(req, res, p, u)
    const pub = p.match(/^\/__public\/(light|glass|night|custom)_(fa|en)_(active|expired|limited)$/)
    if (pub) {
      const style = { brand: 'ایران‌نت', look: pub[1], accent: pub[1] === 'custom' ? '#e11d48' : '', background: pub[1] === 'custom' ? '#fff7ed' : '', foreground: pub[1] === 'custom' ? '#431407' : '', support_url: 'https://t.me/irannet_support' }
      if (pub[2] === 'en') style.brand = 'IranNet'
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
      return res.end(await renderPage(style, pub[2], pub[3], false))
    }
    let f = path.join(DIST, p === '/' ? 'index.html' : p)
    if (!fs.existsSync(f) || fs.statSync(f).isDirectory()) f = path.join(DIST, 'index.html')
    let data = fs.readFileSync(f)
    if (f.endsWith('index.html')) {
      const lang = u.searchParams.get('lang') || 'fa', theme = u.searchParams.get('theme') || 'light'
      data = Buffer.from(data.toString().replace('<head>', `<head><script>try{localStorage.setItem('panel.lang','${lang}');localStorage.setItem('panel.theme','${theme}')}catch(e){}</script>`))
    }
    res.writeHead(200, { 'Content-Type': mime[path.extname(f)] || 'application/octet-stream' })
    res.end(data)
  })
  return new Promise((ok) => server.listen(port, '127.0.0.1', () => ok(server)))
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const port = Number(process.argv[2] || 8413)
  await start(port)
  console.log('vpn panel fixtures on http://127.0.0.1:' + port)
}
