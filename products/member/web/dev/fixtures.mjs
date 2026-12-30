// A stand-in for the member bot's panel API with realistic data, so the pages
// can be opened and screenshotted without Postgres, NATS or Telegram.
//   node dev/fixtures.mjs [port]      then open http://127.0.0.1:<port>/?theme=dark#/channels
// It serves the built app (internal/web/dist) and keeps changes in memory.
import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const DIST = process.env.DIST || path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../internal/web/dist')
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
const day = (i) => new Date(Date.now() - i * 86400000).toISOString().slice(0, 10)
const ALL = { channels: true, bots: true, stats: true, admins: true, settings: true }
const NONE = { channels: false, bots: false, stats: false, admins: false, settings: false }

const channels = [
  ['سینمای بدون سانسور', 'cinema_nocut', -1001100000001, true, 128, 31, 9],
  ['دانلود سریال تازه', 'series_today', -1001100000002, false, 96, 22, 0],
  ['آموزش پایتون فارسی', 'python_fa', -1001100000003, false, 44, 8, 0],
  ['کانال خصوصی اخبار', '', -1001100000004, true, 17, 2, 6],
  ['موسیقی روز', 'music_day_ir', -1001100000005, false, 0, 0, 0],
].map(([title, username, chat_id, accept_requests, joined, left, requested], i) => ({
  chat_id, title, username,
  invite_url: username ? 'https://t.me/' + username : i === 3 ? 'https://t.me/+Qx8dT2mLpW41ZjQ0' : '',
  link_source: i === 2 ? 'own' : 'bot', link_url: i === 2 ? 'https://t.me/python_fa' : i === 3 ? 'https://t.me/+Qx8dT2mLpW41ZjQ0' : '',
  state: i === 4 ? 'lost' : 'ok', reason: i === 4 ? 'not_admin' : '', accept_requests,
  rights: { invite_users: i !== 4, post_messages: false, edit_messages: false, delete_messages: false },
  today: { joined, left, requested }, lost_at: i === 4 ? ago(60 * 30) : null, created_at: ago(60 * 24 * (40 - i)),
}))

const series = Array.from({ length: 30 }, (_, i) => {
  const w = [90, 120, 150, 110, 180, 210, 160][i % 7]
  const joined = Math.round(w * (0.8 + (i / 30) * 0.7) + ((i * 37) % 23))
  return { day: day(29 - i), joined, left: Math.round(joined * 0.18 + ((i * 11) % 9)), requested: Math.round(joined * 0.12) }
})
const total = (k, rows = series) => rows.reduce((a, d) => a + d[k], 0)

const ME_ADDR = 'mbrfixturememberaddressaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
const hubBots = [
  { instance: 'up1', product: 'uploader', title: 'فایل‌های سینمایی', address: 'upaddressoneaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', username: 'cinema_files_bot' },
  { instance: 'up2', product: 'uploader', title: 'آرشیو کتاب', address: 'upaddresstwoaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', username: 'book_archive_ir_bot' },
  { instance: 'gd1', product: 'guardian', title: 'محافظ کانال‌ها', address: 'gdaddressoneaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', username: 'guard_movies_bot' },
  { instance: 'mb1', product: 'member', title: 'ممبر', address: ME_ADDR, username: 'member_helper_bot' },
]
const pairs = [
  { address: hubBots[0].address, product: 'uploader', username: 'cinema_files_bot', label: 'فایل‌های سینمایی', role: 'provider', key_id: 2, connected: true, rotating: false, connected_at: ago(60 * 24 * 12), last_seen_at: ago(3) },
  { address: hubBots[2].address, product: 'guardian', username: 'guard_movies_bot', label: 'محافظ کانال‌ها', role: 'provider', key_id: 1, connected: false, rotating: false, last_error: 'no_answer' },
]
const features = [
  ['channel_notices', 'اعلان‌ها', 'اعلان قطع و وصل کانال', 'خاموش: قطع یا برگشتن دسترسی کانال به مدیرها خبر داده نمی‌شود.'],
  ['named_links', 'ربات‌های وصل', 'لینک ورود برای ربات‌های دیگر', 'خاموش: برای ربات‌های وصل (مثل تبلیغات) لینک تازه ساخته نمی‌شود؛ لینک‌های قبلی کار می‌کنند.'],
  ['stats', 'آمار', 'آمار ورود و خروج', 'خاموش: صفحه و عددهای آمار دیده نمی‌شوند. شمارش ادامه دارد چون ربات تبلیغات به آن نیاز دارد.'],
].map(([key, group, fa, help_fa]) => ({ key, group, fa, help_fa, default: true, on: true }))
const admins = [
  { telegram_id: 111222333, owner: true, perms: ALL },
  { telegram_id: 444555666, owner: false, perms: { ...NONE, channels: true, stats: true } },
  { telegram_id: 777888999, owner: false, perms: { ...NONE, stats: true } },
]
const settings = { 'notify.channel_state': true, 'channels.auto_invite_link': true }
const links = [
  { chat_id: channels[0].chat_id, name: 'تبلیغ اینستاگرام', joined: 212 }, { chat_id: channels[0].chat_id, name: 'کانال همکار', joined: 143 },
  { chat_id: channels[1].chat_id, name: 'استوری', joined: 98 }, { chat_id: channels[3].chat_id, name: 'گروه خانوادگی', joined: 17 },
]

const json = (res, v, code = 200) => { res.writeHead(code, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' }); res.end(JSON.stringify(v)) }
const body = (req) => new Promise((ok) => { let s = ''; req.on('data', (c) => (s += c)); req.on('end', () => ok(s ? JSON.parse(s) : {})) })
const settingList = () => Object.entries(settings).map(([key, on]) => ({ key, default: true, value: on ? '1' : '0', on }))
const dashboard = () => ({
  channels: { total: channels.length, ok: channels.filter((c) => c.state === 'ok').length, lost: channels.filter((c) => c.state === 'lost').length },
  bots_connected: pairs.filter((p) => p.connected).length, bus: true, today: series.at(-1), days: series,
  attention: [
    ...channels.filter((c) => c.state === 'lost').map((c) => ({ kind: 'channel_lost', chat_id: c.chat_id, title: c.title, reason: c.reason })),
    ...pairs.filter((p) => p.last_error).map((p) => ({ kind: 'link_error', username: p.username, code: p.last_error })),
  ],
})

async function api(req, res, p, u) {
  let m
  const get = req.method === 'GET'
  if (p === '/api/me') return json(res, { telegram_id: 111222333, owner: true, perms: ALL, instance: 'mb1', bot_username: 'member_helper_bot', bus: true })
  if (p === '/api/dashboard') return json(res, dashboard())
  if (p === '/api/stats') {
    const n = Number(u.searchParams.get('days') || 30)
    const rows = Array.from({ length: n }, (_, i) => ({ ...series[i % series.length], day: day(n - 1 - i) }))
    return json(res, { days: rows, totals: { joined: total('joined', rows), left: total('left', rows), requested: total('requested', rows) }, links })
  }
  if (p === '/api/features' && get) return json(res, { items: features })
  if ((m = p.match(/^\/api\/features\/(\w+)$/))) {
    const f = features.find((x) => x.key === m[1])
    f.on = (await body(req)).value !== '0'
    return json(res, { items: features })
  }
  if (p === '/api/channels' && get) return json(res, { items: channels, stats_off: false })
  if ((m = p.match(/^\/api\/channels\/(-?\d+)(\/recheck)?$/))) {
    const c = channels.find((x) => String(x.chat_id) === m[1])
    if (!c) return json(res, { error: 'not_found' }, 404)
    if (!m[2]) {
      const b = await body(req)
      if (b.accept_requests !== undefined) c.accept_requests = b.accept_requests
      if (b.link_source) Object.assign(c, { link_source: b.link_source, link_url: b.link_url ?? c.link_url })
    }
    return json(res, { channel: c })
  }
  if (p === '/api/admins' && get) return json(res, { items: admins })
  if (p === '/api/admins') { const b = await body(req); const a = { telegram_id: b.telegram_id, owner: false, perms: b.perms }; admins.push(a); return json(res, { admin: a }, 201) }
  if ((m = p.match(/^\/api\/admins\/(\d+)$/))) {
    const i = admins.findIndex((a) => String(a.telegram_id) === m[1])
    if (req.method === 'DELETE') { admins.splice(i, 1); return json(res, { ok: true }) }
    Object.assign(admins[i].perms, (await body(req)).perms)
    return json(res, { admin: admins[i] })
  }
  if (p === '/api/settings' && get) return json(res, { items: settingList() })
  if (p === '/api/settings') { for (const [k, v] of Object.entries((await body(req)).values)) settings[k] = v === '1'; return json(res, { items: settingList() }) }
  if (p === '/api/links/self') return json(res, { address: ME_ADDR, product: 'member', username: 'member_helper_bot' })
  if (p === '/api/links' && get) return json(res, { items: pairs })
  if (p === '/api/links') { const b = await body(req); const x = { ...b, role: 'provider', key_id: 1, connected: false, rotating: false }; pairs.push(x); return json(res, { link: x, key_id: 1, key: 'fixture' }, 201) }
  if ((m = p.match(/^\/api\/links\/([^/]+)\/(connected|rotate)$/))) {
    const x = pairs.find((q) => q.address === m[1])
    if (m[2] === 'connected') { Object.assign(x, { connected: true, last_error: '', connected_at: ago(0), last_seen_at: ago(0) }); return json(res, { link: x }) }
    return json(res, { link: x, key_id: 2, key: 'fixture' })
  }
  if (req.method === 'DELETE' && (m = p.match(/^\/api\/links\/([^/]+)$/))) { pairs.splice(pairs.findIndex((q) => q.address === m[1]), 1); return json(res, { ok: true }) }
  return json(res, { error: 'not_found' }, 404)
}

const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2' }

export function start(port) {
  const server = http.createServer(async (req, res) => {
    const u = new URL(req.url, 'http://x'), p = u.pathname
    let m
    if (p === '/api/bots') return json(res, hubBots.map(({ instance, product, title }) => ({ instance, product, title })))
    if ((m = p.match(/^\/bots\/([^/]+)\/api\/(.*)$/))) {
      const b = hubBots.find((x) => x.instance === m[1])
      if (m[2] === 'links/self' && b) return json(res, { address: b.address, product: b.product, username: b.username })
      return json(res, { ok: true })
    }
    if (p.startsWith('/api/')) return api(req, res, p, u)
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
  const port = Number(process.argv[2] || 8411)
  await start(port)
  console.log('member panel fixtures on http://127.0.0.1:' + port)
}
