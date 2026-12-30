// The sales screens' part of the fixture server: codes, templates, custom plan,
// trial, referral and broadcasts, with realistic Persian data.
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
const inDays = (d) => new Date(Date.now() + d * 86400000).toISOString()

const discount = (id, code, o) => ({
  id, code, percent: 0, amount_minor: 0, currency: '', max_uses: 0, per_user: 1, min_order_minor: 0, expires_at: null, enabled: true, used: 0, created_at: ago(60 * 24 * id), ...o,
})
const discounts = [
  discount(4, 'YALDA30', { percent: 30, max_uses: 100, used: 37, expires_at: inDays(4) }),
  discount(3, 'WELCOME', { percent: 10, used: 214 }),
  discount(2, 'VIP50', { amount_minor: 50000, currency: 'IRT', max_uses: 20, used: 20, min_order_minor: 250000 }),
  discount(1, 'NOROOZ', { percent: 25, enabled: false, used: 88, expires_at: ago(60 * 24 * 200) }),
]
const templates = [1, 2, 5, 10, 20, 30, 50, 100, 200].map((gb) => ({ gb, days: 30, title: `${gb.toLocaleString('fa-IR')} گیگ — ۳۰ روزه` }))
const settings = {
  custom: { enabled: true, gb_price_minor: 6000, day_price_minor: 1500, gb_min: 5, gb_max: 200, days_min: 7, days_max: 90 },
  trial: { enabled: true, mb: 500, hours: 24, per_user: 1, location_id: 1 },
  referral: { enabled: true, percent: 10 },
}
const active = {
  custom: (s) => s.enabled && s.gb_price_minor > 0 && s.day_price_minor > 0,
  trial: (s) => s.enabled && s.mb > 0 && s.hours > 0,
  referral: (s) => s.enabled && s.percent > 0,
}
const inviters = [['sina_dev', 90210000, 14, 486000], ['maryam.k', 90217331, 9, 271000], ['reza_1370', 90214662, 4, 92000], ['amir_h', 90229324, 2, 26000], ['', 90236655, 1, 0]]
  .map(([username, inviter_id, invited, earned]) => ({ inviter_id, username, invited, earned: earned ? { IRT: earned } : {} }))

const bc = (id, o) => ({
  id, button_title: '', button_url: '', audience: 'all', status: 'done', reason: '', wait_until: null, created_at: ago(60 * 30 * id), finished_at: ago(60 * 29),
  total: 1240, left: 0, sent: 1180, failed: 3, blocked: 57, unknown: 0, kind: 'text', pin: false, auto_delete_minutes: 0,
  messages: 0, deleted: 0, delete_requested_at: null, ...o,
})
const broadcasts = [
  bc(3, { text: 'دوستان عزیز 🌙\nتخفیف شب یلدا با کد YALDA30 تا چهار روز دیگر فعال است. همین حالا سرویس خود را تمدید کنید.', button_title: 'خرید سرویس', button_url: 'https://t.me/iranvpn_shop_bot', status: 'running', created_at: ago(2), finished_at: null, total: 1262, left: 804, sent: 441, failed: 1, blocked: 16 }),
  bc(2, { text: 'سرویس شما تمام شده است. با کد WELCOME ده درصد تخفیف بگیرید.', audience: 'expired', kind: 'copy', pin: true, auto_delete_minutes: 1440, messages: 188, created_at: ago(60 * 24 * 3), total: 212, sent: 188, blocked: 22, failed: 1, unknown: 1 }),
  bc(1, { text: 'امشب از ساعت ۲ تا ۳ بامداد سرور آلمان به‌روزرسانی می‌شود و ممکن است قطعی کوتاه داشته باشید.', audience: 'active', status: 'cancelled', created_at: ago(60 * 24 * 12), total: 640, left: 512, sent: 128, failed: 0, blocked: 0 }),
]
const audiences = { all: 1262, active: 637, expired: 212, never: 381 }

const codesSwitch = { key: 'discounts', group: 'فروش', fa: 'کد تخفیف', help_fa: 'با خاموش کردن، مشتری دیگر کد تخفیف وارد نمی‌کند.', default: true, on: true }

export async function salesApi(req, p, u, json, body, products) {
  const get = req.method === 'GET'
  let m
  if (p === '/api/features') return json({ items: [codesSwitch] })
  if (p === '/api/features/discounts') { codesSwitch.on = (await body()).value !== '0'; return json({ items: [codesSwitch] }) }
  if (p === '/api/discounts' && get) return json({ items: discounts })
  if (p === '/api/discounts') { const d = discount(10 + discounts.length, '', await body()); discounts.unshift(d); return json({ discount: d }, 201) }
  if ((m = p.match(/^\/api\/discounts\/(\d+)$/))) {
    const i = discounts.findIndex((x) => String(x.id) === m[1])
    if (req.method === 'DELETE') { discounts.splice(i, 1); return json({ ok: true }) }
    Object.assign(discounts[i], await body()); return json({ discount: discounts[i] })
  }
  if (p === '/api/plan-templates') return json({ items: templates })
  if (p === '/api/plan-templates/import') { const b = await body(); return json({ created: b.gb.map((g) => 100 + g), skipped: [] }, 201) }
  if (p === '/api/sales/referral/totals') return json({ paid: { IRT: 903000 }, reversed: { IRT: 28000 }, items: inviters, next: null })
  if ((m = p.match(/^\/api\/sales\/(custom|trial|referral)$/))) {
    if (!get) Object.assign(settings[m[1]], await body())
    return json({ ...settings[m[1]], active: active[m[1]](settings[m[1]]) })
  }
  if (p === '/api/broadcasts' && get) return json({ items: broadcasts, audiences })
  if (p === '/api/broadcasts/preview') return json({ ok: true })
  if (p === '/api/broadcasts') { const b = await body(); const x = bc(4, { ...b, status: 'running', left: audiences[b.audience], total: audiences[b.audience], sent: 0, blocked: 0, failed: 0 }); broadcasts.unshift(x); return json({ broadcast: x }, 201) }
  if ((m = p.match(/^\/api\/broadcasts\/(\d+)\/(pause|resume|cancel|confirm|delete-messages)$/))) {
    const x = broadcasts.find((q) => String(q.id) === m[1])
    x.status = { pause: 'paused', resume: 'running', cancel: 'cancelled', confirm: 'running' }[m[2]] ?? x.status
    return json({ broadcast: x })
  }
  return false
}
