// The banner side of the fixture server: six channels (one without the delete
// right), a tag tree, five banners with replies, three campaigns in three
// states, a day plan with every state, and two templates. In memory only.
const EVERY = 127
const B = (text, url) => ({ text, url })
const tags = [
  { id: 1, name: 'سرگرمی', parent_id: 0 }, { id: 2, name: 'فیلم', parent_id: 1 }, { id: 3, name: 'سریال', parent_id: 1 }, { id: 4, name: 'موزیک', parent_id: 1 },
  { id: 5, name: 'آموزش', parent_id: 0 }, { id: 6, name: 'فناوری', parent_id: 5 }, { id: 7, name: 'کتاب', parent_id: 0 },
]
const chat = (o) => ({ username: '', ok: true, reason: '', missing: [], tags: [], rights: { post: true, edit: true, delete: true }, post_buttons: { enabled: false, rows: [] }, ...o })
const chats = [
  chat({ chat_id: -1001100000001, title: 'سینمای بدون سانسور', username: 'cinema_nocut', member_count: 48200, tags: [2], post_buttons: { enabled: true, rows: [[B('عضویت در ربات فیلم', 'https://t.me/cinema_files_bot')], [B('کانال پشتیبانی', 'https://t.me/cinema_support'), B('قوانین', 'https://example.com/rules')]] } }),
  chat({ chat_id: -1001100000002, title: 'دانلود سریال تازه', username: 'series_today', member_count: 31500, tags: [3] }),
  chat({ chat_id: -1001100000003, title: 'آموزش پایتون فارسی', username: 'python_fa', member_count: 12800, tags: [5] }),
  chat({ chat_id: -1001100000004, title: 'موزیک روز', username: 'music_day_ir', member_count: 22100, tags: [4], ok: false, reason: 'no_delete_right', missing: ['no_delete_right'], rights: { post: true, edit: true, delete: false } }),
  chat({ chat_id: -1001100000005, title: 'اخبار فناوری', username: 'tech_news_fa', member_count: 9400, tags: [6] }),
  chat({ chat_id: -1001100000006, title: 'کتاب‌خوان‌ها', username: 'bookworms_ir', member_count: 5600, tags: [7] }),
]
const rep = (id, minutes) => ({ message_id: id, minutes })
const banners = [
  { id: 1, name: 'تخفیف ویژهٔ اشتراک پریمیوم', keep_as_last: true, pin: false, delete_previous: false, buttons: [[B('خرید اشتراک', 'https://example.com/premium')], [B('مشاهدهٔ پلن‌ها', 'https://example.com/plans'), B('پشتیبانی', 'https://t.me/support_bot')]], replies: [rep(4012, 30), rep(4013, 45)], version: 3, created_at: 0 },
  { id: 2, name: 'معرفی سریال تازه', keep_as_last: false, pin: true, delete_previous: false, buttons: [[B('تماشای قسمت اول', 'https://example.com/series')]], replies: [rep(4020, 40), rep(4021, 40)], version: 1, created_at: 0 },
  { id: 3, name: 'کمپین نوروزی', keep_as_last: false, pin: false, delete_previous: true, buttons: [], replies: [rep(4030, 60)], version: 2, created_at: 0 },
  { id: 4, name: 'دورهٔ پایتون از صفر', keep_as_last: true, pin: true, delete_previous: true, buttons: [[B('ثبت‌نام', 'https://example.com/python')]], replies: [rep(4040, 20), rep(4041, 20), rep(4042, 30)], version: 1, created_at: 0 },
  { id: 5, name: 'همکاری در تبلیغات', keep_as_last: false, pin: false, delete_previous: false, buttons: [], replies: [], version: 1, created_at: 0 },
]
// What every banner has besides its post: stays the whole cycle, replies one after another, normal emoji.
const modes = { stay_full_cycle: true, lifetime_minutes: 0, reply_mode: 'sequential', repeat_every_minutes: 0, repeat_delete_minutes: 0, premium: false, has_custom_emoji: false }
banners.forEach((b, i) => Object.assign(b, modes, i === 0 ? { stay_full_cycle: false, lifetime_minutes: 30, reply_mode: 'repeat', repeat_every_minutes: 5, repeat_delete_minutes: 2, premium: true, has_custom_emoji: true } : {}))
// The bot's last premium test: it was checked and can not post custom emoji.
const premium = { checked: true, capable: false, chat_id: -1001100000001, checked_at: Date.now() - 3600000 }
const win = (days, from, to) => ({ days, from, to })
const camp = (o) => ({ ended_reason: '', end_at: 0, min_member_count: 0, tags: [], chats: [], rotation_minutes: 60, delete_after_minutes: 0, version: 1, ...o })
const campaigns = [
  camp({ id: 1, name: 'کمپین عصرانهٔ فیلم و سریال', state: 'running', banners: [1, 2], tags: [2, 3], windows: [win(EVERY, 960, 1380)], interval_minutes: 90, order: 'rotate', rotation_minutes: 45, min_member_count: 10000, end_at: Date.now() + 20 * 86400000 }),
  camp({ id: 2, name: 'کمپین صبحگاهی', state: 'paused', banners: [3, 5], chats: [-1001100000005, -1001100000006], windows: [win(EVERY, 480, 840)], interval_minutes: 120, order: 'random', version: 4 }),
  camp({ id: 3, name: 'دورهٔ پایتون', state: 'draft', banners: [4], tags: [5], windows: [win(74, 540, 720)], interval_minutes: 60, order: 'rotate' }),
]
let templates = [
  { id: 1, kind: 'banner', name: 'بنر با دو دکمه و پاسخ نیم‌ساعته', data: { keep_as_last: true, pin: false, delete_previous: false, buttons: [[B('خرید', 'https://example.com/buy'), B('اطلاعات بیشتر', 'https://example.com/info')]], reply_minutes: [30, 30] } },
  { id: 2, kind: 'campaign', name: 'عصرها، هر ۹۰ دقیقه', data: { windows: [win(EVERY, 960, 1380)], interval_minutes: 90, order: 'rotate', rotation_minutes: 45, delete_after_minutes: 0, min_member_count: 5000 } },
]

const tehranToday = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Tehran' }).format(new Date())
const ms = (day, minute) => Date.parse(day + 'T00:00:00+03:30') + minute * 60000
const total = (b) => b.replies.reduce((a, r) => a + r.minutes, 0) || 40

/** Sends of one day from the running and the paused campaign; "now" is 18:10 so a day shows every state. */
function dayItems(day, f) {
  const today = tehranToday(), NOW = 18 * 60 + 10, out = []
  for (const c of campaigns.filter((x) => x.state === 'running' || x.state === 'paused')) {
    if (c.state === 'paused' && day > today) continue
    const reach = chats.filter((ch) => c.chats.includes(ch.chat_id) || (ch.tags.some((t) => c.tags.includes(t) || tags.find((x) => x.id === t)?.parent_id && c.tags.includes(tags.find((x) => x.id === t).parent_id)) && ch.member_count >= c.min_member_count))
    reach.forEach((ch, ci) => {
      const w = c.windows[0]
      for (let at = w.from + ci * 20, i = 0; at < w.to; at += c.interval_minutes, i++) {
        const b = banners.find((x) => x.id === c.banners[i % c.banners.length])
        const end = Math.min(at + total(b), w.to)
        let state = day < today ? 'done' : day > today ? 'projected' : end <= NOW ? 'done' : at <= NOW ? 'live' : at <= NOW + 180 ? 'planned' : 'projected'
        if (state === 'done' && c.state === 'paused' && i === 1) state = 'uncertain'
        if (state === 'done' && c.state === 'paused' && ci === 1 && i === 0) state = 'failed'
        if (state === 'done' && at + total(b) > w.to) state = 'cut'
        out.push({ at: ms(day, at), end: ms(day, end), state, campaign: { id: c.id, name: c.name }, banner: { id: b.id, name: b.name }, channel: { chat_id: ch.chat_id, title: ch.title } })
      }
    })
  }
  return out.filter((e) => (!f.campaign || e.campaign.id === f.campaign) && (!f.channel || e.channel.chat_id === f.channel))
}

const send = (res, v, code = 200) => { res.writeHead(code, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' }); res.end(JSON.stringify(v)) }
const pick = (list, id) => list.find((x) => String(x.id) === id)

/** Returns true when the request was one of the banner calls. */
export async function bannerApi(req, res, p, u, body, flags) {
  let m
  const m2 = (re) => (m = p.match(re))
  if (p === '/api/chats') return send(res, { items: flags.noChats ? [] : chats }), true
  if (m2(/^\/api\/chats\/(-?\d+)\/(recheck|tags|post-buttons)$/)) {
    const c = chats.find((x) => String(x.chat_id) === m[1])
    if (m[2] === 'tags') c.tags = (await body(req)).tags
    if (m[2] === 'post-buttons') c.post_buttons = await body(req)
    if (m[2] === 'recheck') await new Promise((r) => setTimeout(r, 400))
    return send(res, { chat: c }), true
  }
  if (p === '/api/chat-tags' && req.method === 'GET') return send(res, { items: flags.noChats ? [] : tags }), true
  if (p === '/api/chat-tags') { const b = await body(req); const t = { id: tags.length + 8, name: b.name, parent_id: b.parent_id }; tags.push(t); return send(res, { tag: t }, 201), true }
  if (m2(/^\/api\/chat-tags\/(\d+)$/)) {
    const t = pick(tags, m[1])
    if (req.method === 'DELETE') { tags.splice(tags.indexOf(t), 1); return send(res, { ok: true }), true }
    Object.assign(t, await body(req))
    return send(res, { tag: t }), true
  }
  if (p === '/api/premium') return send(res, { premium }), true
  if (p === '/api/premium/check') { Object.assign(premium, { checked_at: Date.now() }); return send(res, { premium, left: false }), true }
  if (p === '/api/banners') return send(res, { items: banners }), true
  if (m2(/^\/api\/banners\/(\d+)$/)) {
    const b = pick(banners, m[1])
    if (req.method === 'GET') return send(res, { banner: b }), true
    if (req.method === 'DELETE') { banners.splice(banners.indexOf(b), 1); return send(res, { ok: true }), true }
    const input = await body(req)
    if (flags.stale || input.version !== b.version) return send(res, { error: 'stale' }, 409), true
    Object.assign(b, input, { version: b.version + 1 })
    return send(res, { banner: b }), true
  }
  if (p === '/api/campaigns' && req.method === 'GET') return send(res, { items: campaigns }), true
  if (p === '/api/campaigns') { const c = camp({ ...(await body(req)), id: campaigns.length + 1, state: 'draft', version: 1 }); campaigns.push(c); return send(res, { campaign: c }, 201), true }
  if (m2(/^\/api\/campaigns\/(\d+)(?:\/(pause|resume|end))?$/)) {
    const c = pick(campaigns, m[1])
    if (req.method === 'GET') return send(res, { campaign: c }), true
    if (req.method === 'DELETE') { campaigns.splice(campaigns.indexOf(c), 1); return send(res, { ok: true }), true }
    const input = await body(req)
    if (flags.stale || input.version !== c.version) return send(res, { error: 'stale' }, 409), true
    if (m[2]) Object.assign(c, { pause: { state: 'paused' }, resume: { state: 'running' }, end: { state: 'ended', ended_reason: 'manual' } }[m[2]])
    else if (input.name === 'bad') return send(res, { error: 'invalid', field: 'interval_minutes' }, 400), true
    else Object.assign(c, input)
    c.version++
    return send(res, { campaign: c }), true
  }
  if (p === '/api/timeline') {
    const day = u.searchParams.get('day') || tehranToday()
    return send(res, { day, items: dayItems(day, { campaign: Number(u.searchParams.get('campaign')) || 0, channel: Number(u.searchParams.get('channel')) || 0 }) }), true
  }
  if (p === '/api/templates' && req.method === 'GET') return send(res, { items: templates }), true
  if (p === '/api/templates') { const b = await body(req); const t = { id: templates.length + 3, ...b }; templates.push(t); return send(res, { template: t }, 201), true }
  if (m2(/^\/api\/templates\/(\d+)$/)) { templates = templates.filter((t) => String(t.id) !== m[1]); return send(res, { ok: true }), true }
  return false
}
