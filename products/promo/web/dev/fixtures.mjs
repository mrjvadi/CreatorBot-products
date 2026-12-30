// A stand-in for the promo bot's panel API with realistic data, so the pages
// can be opened and screenshotted without Postgres, NATS or Telegram.
//   node dev/fixtures.mjs [port]      then open http://127.0.0.1:<port>/hub/bots/pr1/?theme=dark#/ads
// It serves the built app (internal/web/dist) and keeps changes in memory.
import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { bannerApi } from './fixturesBanners.mjs'

const DIST = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../internal/web/dist')
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
const day = (i) => new Date(Date.now() - i * 86400000).toISOString().slice(0, 10)
const ALL = { ads: true, banners: true, channels: true, bots: true, stats: true, admins: true, settings: true }
const NONE = { ads: false, banners: false, channels: false, bots: false, stats: false, admins: false, settings: false }
const EVERY = 127

const addr = (s) => (s + 'a'.repeat(26)).slice(0, 26)
const hubBots = [
  { instance: 'up1', product: 'uploader', title: 'فایل‌های سینمایی', address: addr('upone'), username: 'cinema_files_bot' },
  { instance: 'up2', product: 'uploader', title: 'آرشیو کتاب', address: addr('uptwo'), username: 'book_archive_ir_bot' },
  { instance: 'gd1', product: 'guardian', title: 'محافظ کانال‌ها', address: addr('gdone'), username: 'guard_movies_bot' },
  { instance: 'up3', product: 'uploader', title: 'موزیک‌باکس', address: addr('upthree'), username: 'musicbox_dl_bot' },
  { instance: 'pr1', product: 'promo', title: 'ربات تبلیغات', address: addr('promo'), username: 'promo_helper_bot' },
]
const ME_ADDR = hubBots[4].address
const pairs = [
  { address: hubBots[0].address, product: 'uploader', username: 'cinema_files_bot', label: 'فایل‌های سینمایی', role: 'provider', key_id: 2, connected: true, rotating: false, connected_at: ago(60 * 24 * 12), last_seen_at: ago(1) },
  { address: hubBots[1].address, product: 'uploader', username: 'book_archive_ir_bot', label: 'آرشیو کتاب', role: 'provider', key_id: 1, connected: true, rotating: false, connected_at: ago(60 * 24 * 6), last_seen_at: ago(2) },
  { address: hubBots[3].address, product: 'uploader', username: 'musicbox_dl_bot', label: 'موزیک‌باکس', role: 'provider', key_id: 1, connected: true, rotating: false, connected_at: ago(60 * 24 * 3), last_seen_at: ago(18), last_error: 'no_answer' },
  { address: hubBots[2].address, product: 'guardian', username: 'guard_movies_bot', label: 'محافظ کانال‌ها', role: 'provider', key_id: 1, connected: false, rotating: false },
]
const memberPair = { address: addr('member'), product: 'member', username: 'member_helper_bot', label: 'ممبر', role: 'consumer', key_id: 1, connected: true, rotating: false, connected_at: ago(60 * 24 * 20), last_seen_at: ago(4) }

const tags = [{ id: 1, name: 'فیلم' }, { id: 2, name: 'موزیک' }, { id: 3, name: 'کتاب' }]
const botTags = { [hubBots[0].address]: [1], [hubBots[1].address]: [3], [hubBots[3].address]: [2], [hubBots[2].address]: [] }

const target = (kind, tagIds = [], bots = []) => ({ kind, tags: tagIds, bots })
const ad = (o) => ({ chat_id: -1001100000000 - o.id, url: 'https://t.me/' + 'chan' + o.id, label: '', style: 'default', mandatory: false, target: target('all'), windows: [], starts_at: 0, ends_at: 0, priority: 0, stop_after_joins: 0, state: 'active', ended_reason: '', version: 1, joins: 0, shown_now: true, reach: 3, ...o })
const ads = [
  ad({ id: 1, title: 'سینمای بدون سانسور', label: 'عضویت در سینمای بدون سانسور', style: 'primary', target: target('tags', [1]), windows: [{ days: EVERY, from: 480, to: 1200 }], joins: 212, reach: 1, priority: 10 }),
  ad({ id: 2, title: 'دانلود سریال تازه', label: 'سریال‌های روز را اینجا ببین', style: 'success', windows: [{ days: EVERY, from: 1200, to: 120 }], joins: 96, shown_now: false, priority: 5 }),
  ad({ id: 3, title: 'موزیک روز', label: 'عضویت در موزیک روز', mandatory: true, target: target('tags', [2]), stop_after_joins: 500, joins: 340, reach: 1 }),
  ad({ id: 4, title: 'آموزش پایتون فارسی', label: 'پایتون را از صفر یاد بگیر', state: 'paused', windows: [{ days: 79, from: 540, to: 1020 }], shown_now: false, joins: 44, reach: 3 }),
  ad({ id: 5, title: 'کانال خصوصی اخبار', label: 'عضویت در کانال خصوصی اخبار', chat_id: 0, url: 'https://t.me/+Qx8dT2mLpW41ZjQ0', state: 'draft', target: target('bots', [], [hubBots[0].address]), shown_now: false, reach: 1 }),
  ad({ id: 6, title: 'تخفیف ویژه کتاب', label: 'تخفیف کتاب‌ها', state: 'ended', ended_reason: 'joins', stop_after_joins: 150, joins: 150, shown_now: false, target: target('tags', [3]), reach: 1 }),
]
const nextId = () => Math.max(...ads.map((a) => a.id)) + 1

const channels = [
  ['سینمای بدون سانسور', 'cinema_nocut', true], ['دانلود سریال تازه', 'series_today', true], ['آموزش پایتون فارسی', 'python_fa', true],
  ['موزیک روز', 'music_day_ir', true], ['کانال خصوصی اخبار', '', false],
].map(([title, username, ok], i) => ({ chat_id: -1001100000001 - i, title, username, url: username ? 'https://t.me/' + username : '', accepts_requests: false, ok, member: 'member_helper_bot' }))

const perDay = Array.from({ length: 30 }, (_, i) => {
  const w = [30, 42, 55, 38, 61, 70, 48][i % 7]
  const joined = Math.round(w * (0.8 + (i / 30) * 0.6) + ((i * 7) % 9))
  return { key: day(29 - i), joined, left: Math.round(joined * 0.16 + ((i * 5) % 4)) }
})
const sum = (rows, k) => rows.reduce((a, r) => a + r[k], 0)
const admins = [
  { telegram_id: 111222333, owner: true, perms: ALL },
  { telegram_id: 444555666, owner: false, perms: { ...NONE, ads: true, stats: true } },
  { telegram_id: 777888999, owner: false, perms: { ...NONE, stats: true } },
]
const settings = { 'buttons.max_per_bot': '', 'banners.reminder_minutes': '15', 'banners.default_from': '', 'banners.default_to': '' }

const botViews = () => pairs.filter((p) => p.connected).map((p) => ({ address: p.address, product: p.product, username: p.username, label: p.label, tags: botTags[p.address] ?? [], last_pull_at: p.last_seen_at, last_error: p.last_error ?? '', active_ads: 2 }))
const dashboard = () => ({
  running: ads.filter((a) => a.state === 'active').length, shown_now: ads.filter((a) => a.state === 'active' && a.shown_now).length,
  waiting: ads.filter((a) => a.state === 'paused' || a.state === 'draft').length, bots: botViews().length, bus: true,
  next_changes: [
    { ad_id: 2, title: 'دانلود سریال تازه', at: Date.now() + 95 * 60000, on: true },
    { ad_id: 1, title: 'سینمای بدون سانسور', at: Date.now() + 3 * 3600000, on: false },
    { ad_id: 1, title: 'سینمای بدون سانسور', at: Date.now() + 17 * 3600000, on: true },
  ],
  joins_today: perDay.at(-1).joined, joins_7d: sum(perDay.slice(-7), 'joined'),
})
const settingItems = () => [
  { key: 'buttons.max_per_bot', fa: 'بیشترین دکمهٔ تبلیغ روی هر ربات', default: '5', min: 0, max: 10, value: settings['buttons.max_per_bot'] },
  { key: 'banners.reminder_minutes', fa: 'یادآوری', default: '10', min: 0, max: 120, value: settings['banners.reminder_minutes'] },
  { key: 'banners.default_from', fa: 'شروع', default: '480', min: 0, max: 1439, value: settings['banners.default_from'] },
  { key: 'banners.default_to', fa: 'پایان', default: '1380', min: 0, max: 1439, value: settings['banners.default_to'] },
]

const json = (res, v, code = 200) => { res.writeHead(code, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' }); res.end(JSON.stringify(v)) }
const body = (req) => new Promise((ok) => { let s = ''; req.on('data', (c) => (s += c)); req.on('end', () => ok(s ? JSON.parse(s) : {})) })
const change = (a) => ({ ad: a, effective_within_seconds: 60 })

async function adsApi(req, res, p, flags) {
  let m
  if (p === '/api/ads' && req.method === 'GET') return json(res, { items: ads })
  if (p === '/api/ads') {
    const b = await body(req)
    const a = ad({ ...b, id: nextId(), state: 'draft', version: 1, shown_now: false, reach: 3, joins: 0, label: b.label || 'عضویت در ' + b.title })
    ads.push(a)
    return json(res, change(a), 201)
  }
  if ((m = p.match(/^\/api\/ads\/(\d+)(?:\/(pause|resume|end))?$/))) {
    const a = ads.find((x) => String(x.id) === m[1])
    if (!a) return json(res, { error: 'not_found' }, 404)
    if (req.method === 'GET') return json(res, { ad: a })
    if (req.method === 'DELETE') { ads.splice(ads.indexOf(a), 1); return json(res, { ok: true }) }
    const b = await body(req)
    if (flags.stale && m[2] === undefined) return json(res, { error: 'stale' }, 409)
    if (b.version !== a.version) return json(res, { error: 'stale' }, 409)
    if (m[2]) Object.assign(a, { pause: { state: 'paused', shown_now: false }, resume: { state: 'active' }, end: { state: 'ended', ended_reason: 'manual', shown_now: false } }[m[2]])
    else {
      if (b.title === 'bad') return json(res, { error: 'invalid', field: 'title' }, 400)
      Object.assign(a, b)
    }
    a.version++
    return json(res, change(a))
  }
  return null
}

async function api(req, res, p, u, flags) {
  let m
  const get = req.method === 'GET'
  if (p === '/api/me') return json(res, { telegram_id: 111222333, owner: true, perms: ALL, instance: 'pr1', bot_username: 'promo_helper_bot', bus: true, timezone: 'Asia/Tehran' })
  if (p === '/api/dashboard') return json(res, dashboard())
  if (p === '/api/stats') {
    const n = Number(u.searchParams.get('days') || 30)
    const rows = Array.from({ length: n }, (_, i) => ({ ...perDay[i % perDay.length], key: day(n - 1 - i) }))
    return json(res, { days: n, per_day: rows, per_ad: ads.filter((a) => a.joins > 0).map((a) => ({ key: a.id, joined: a.joins, left: Math.round(a.joins * 0.14) })), per_bot: botViews().map((b, i) => ({ key: b.address, joined: 180 - i * 55, left: 20 - i * 5 })) })
  }
  if (p === '/api/channels') return json(res, flags.noMember ? { enabled: true, channels: [], unreachable: [] } : { enabled: true, channels, unreachable: [] })
  const r = await adsApi(req, res, p, flags)
  if (r !== null) return r
  if (await bannerApi(req, res, p, u, body, flags)) return
  if (p === '/api/bots') return json(res, { items: botViews() })
  if ((m = p.match(/^\/api\/bots\/([^/]+)\/tags$/))) { botTags[m[1]] = (await body(req)).tags; return json(res, { tags: botTags[m[1]] }) }
  if (p === '/api/tags' && get) return json(res, { items: tags })
  if (p === '/api/tags') { const t = { id: tags.length + 1, name: (await body(req)).name }; tags.push(t); return json(res, t, 201) }
  if ((m = p.match(/^\/api\/tags\/(\d+)$/))) {
    const i = tags.findIndex((t) => String(t.id) === m[1])
    if (req.method === 'DELETE') { tags.splice(i, 1); return json(res, { ok: true }) }
    tags[i].name = (await body(req)).name
    return json(res, tags[i])
  }
  if (p === '/api/admins' && get) return json(res, { items: admins })
  if (p === '/api/admins') { const b = await body(req); const a = { telegram_id: b.telegram_id, owner: false, perms: b.perms }; admins.push(a); return json(res, { admin: a }, 201) }
  if ((m = p.match(/^\/api\/admins\/(\d+)$/))) {
    const i = admins.findIndex((a) => String(a.telegram_id) === m[1])
    if (req.method === 'DELETE') { admins.splice(i, 1); return json(res, { ok: true }) }
    Object.assign(admins[i].perms, (await body(req)).perms)
    return json(res, { admin: admins[i] })
  }
  if (p === '/api/settings' && get) return json(res, { items: settingItems() })
  if (p === '/api/settings') { Object.assign(settings, (await body(req)).values); return json(res, { items: settingItems() }) }
  if (p === '/api/links/self') return json(res, { address: ME_ADDR, product: 'promo', username: 'promo_helper_bot' })
  if (p === '/api/links' && get) return json(res, { items: flags.noMember ? pairs : [...pairs, memberPair] })
  if (p === '/api/links') { const b = await body(req); const x = { ...b, role: 'provider', key_id: 1, connected: false, rotating: false }; pairs.push(x); return json(res, { link: x, key_id: 1, key: 'fixture' }, 201) }
  if ((m = p.match(/^\/api\/links\/([^/]+)\/(connected|rotate)$/))) {
    const x = pairs.find((q) => q.address === m[1])
    if (m[2] === 'connected') { Object.assign(x, { connected: true, last_error: '', connected_at: ago(0), last_seen_at: ago(0) }); return json(res, { link: x }) }
    return json(res, { link: x, key_id: 2, key: 'fixture' })
  }
  if (req.method === 'DELETE' && (m = p.match(/^\/api\/links\/([^/]+)$/))) { const i = pairs.findIndex((q) => q.address === m[1]); if (i >= 0) pairs.splice(i, 1); return json(res, { ok: true }) }
  return json(res, { error: 'not_found' }, 404)
}

const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2' }

/** The panel is served where the hub serves it: under /hub/bots/pr1/ (see hubPrefix in @kit/pairing). */
export const BASE = '/hub/bots/pr1/'

/** flags: noMember (no ممبر connected), noChats (the bot is admin nowhere), stale (every save answers "stale"). */
export function start(port, flags = {}) {
  const server = http.createServer(async (req, res) => {
    const u = new URL(req.url, 'http://x'), p = u.pathname
    let m
    if (p === '/hub/api/bots') return json(res, hubBots.map(({ instance, product, title }) => ({ instance, product, title })))
    if ((m = p.match(/^\/hub\/bots\/([^/]+)\/api\/(.*)$/)) && m[1] !== 'pr1') {
      const b = hubBots.find((x) => x.instance === m[1])
      if (m[2] === 'links/self' && b) return json(res, { address: b.address, product: b.product, username: b.username })
      return json(res, { ok: true })
    }
    if (p.startsWith(BASE + 'api/')) return api(req, res, p.slice(BASE.length - 1), u, flags)
    if (!p.startsWith(BASE)) { res.writeHead(302, { Location: BASE + u.search }); return res.end() }
    const rel = p.slice(BASE.length)
    let f = path.join(DIST, rel === '' ? 'index.html' : rel)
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
  const port = Number(process.argv[2] || 8421)
  await start(port)
  console.log('promo panel fixtures on http://127.0.0.1:' + port + BASE)
}
