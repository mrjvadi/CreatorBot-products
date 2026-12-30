// Realistic answers, shaped as API.md says.
const GB = 1024 ** 3
const days = (n) => new Date(Date.now() + n * 86400_000).toISOString()

const svc = (id, title, location, status, used, total, left, extra = {}) => ({
  id, title, location, status, used_bytes: used * GB, total_bytes: total * GB,
  percent: total ? Math.round((used / total) * 100) : null,
  expires_at: left === null ? null : days(left), days_left: left, trial: false, ...extra,
})
const SERVICES = [
  svc(12, 'سه‌ماهه 60 گیگ', 'آلمان', 'active', 52.4, 60, 6),
  svc(15, 'یک‌ماهه نامحدود', 'فنلاند', 'active', 18.2, 0, 23),
  svc(9, 'یک‌ماهه 30 گیگ', 'هلند', 'limited', 30, 30, 4),
  svc(4, 'دوماهه 40 گیگ', 'ترکیه', 'expired', 12, 40, 0),
]
const WALLET_M = { id: 'wallet', kind: 'wallet', label: 'پرداخت از کیف پول', note: '' }
const CARD_M = { id: 'card', kind: 'card', label: 'کارت به کارت', note: 'تأیید رسید معمولاً چند دقیقه طول می‌کشد' }
const STARS_M = { id: 'stars', kind: 'stars', label: 'ستارهٔ تلگرام', note: '' }
const order = (id, o = {}) => ({
  id, code: '', kind: 'buy', title: 'خرید سرویس یک‌ماهه 30 گیگ، آلمان', amount: 150000, base_amount: 150000, discount: 0, discount_code: '',
  currency: 'IRT', status: 'pending', service_id: null, created_at: days(-0.02), balance: 185000, code_offered: true,
  methods: [WALLET_M, CARD_M, STARS_M], payment: null, ...o,
})
const pay = (o) => ({ id: 7, code: 'K7M2QF', method: 'card', status: 'pending', has_receipt: false, stars: 0, ...o })
const paid = { methods: [], payment: pay({ status: 'approved' }), code: 'K7M2QF' }
const ORDERS = {
  41: order(41),
  42: order(42, { balance: 40000, methods: [CARD_M, STARS_M], discount: 30000, discount_code: 'OFF20', amount: 120000 }),
  43: order(43, { code: 'K7M2QF', methods: [], payment: pay({ has_receipt: true }) }),
  44: order(44, { status: 'paid', ...paid }),
  45: order(45, { status: 'fulfilled', service_id: 12, ...paid }),
  46: order(46, { status: 'refunded', ...paid }),
  47: order(47, { code: 'P3XW9D', payment: pay({ status: 'rejected', code: 'P3XW9D' }) }),
  48: order(48, { kind: 'topup', title: 'شارژ کیف پول', status: 'cancelled', methods: [], amount: 100000, base_amount: 100000 }),
}
const HOME = { balances: [{ currency: 'IRT', amount: 185000 }], services: SERVICES.slice(0, 2), orders: [ORDERS[41], ORDERS[43]], announcement: 'سرورهای آلمان ارتقا پیدا کردند؛ سرعت بیشتر در ساعت‌های شلوغ.', trial: true }
const product = (id, title, gb, d, users, price) => ({ id, title, volume_gb: gb, days: d, user_limit: users, price, currency: 'IRT' })
const CATALOG = {
  currency: 'IRT', discounts: true,
  locations: [
    { id: 1, label: 'آلمان', custom: true, products: [product(3, 'یک‌ماهه اقتصادی', 30, 30, 1, 150000), product(4, 'یک‌ماهه ویژه', 80, 30, 2, 320000), product(5, 'سه‌ماهه', 150, 90, 2, 790000), product(6, 'نامحدود یک‌ماهه', null, 30, 1, 450000)] },
    { id: 2, label: 'فنلاند', custom: false, products: [product(7, 'یک‌ماهه', 40, 30, 1, 180000)] },
    { id: 3, label: 'هلند', custom: true, products: [product(8, 'یک‌ماهه', 40, 30, 1, 175000)] },
    { id: 4, label: 'ترکیه', custom: true, products: [product(9, 'یک‌ماهه', 30, 30, 1, 160000)] },
  ],
  custom: { gb_min: 5, gb_max: 200, days_min: 7, days_max: 90, gb_price: 5000, day_price: 1000, currency: 'IRT' },
}
const SUB = 'https://sub.nilvpn.example/s/9fK2mQx7TzLp4c'
const CONFIGS = [
  { name: 'DE-1 Frankfurt', link: 'vless://6f1c2b9a-4d1e-4c8b-9a0e-1f2d3c4b5a69@de1.nilvpn.example:443?type=ws&security=tls&path=%2Fws#DE-1' },
  { name: 'DE-2 Nuremberg', link: 'trojan://s3cretpass@de2.nilvpn.example:8443?security=tls&type=grpc#DE-2' },
]
const e = encodeURIComponent
const app = (id, name, platform, link) => ({ id, name, platform, link, steps: ['برنامه را نصب و یک بار باز کنید.', 'دکمهٔ «افزودن» را بزنید. اگر باز نشد، لینک را کپی و در برنامه وارد کنید.', 'یک سرور انتخاب کنید و اتصال را بزنید.'] })
const connect = (kind) => ({
  kind, last_resort: false, configs: CONFIGS,
  ...(kind === 'configs' ? {} : { link: SUB }),
  apps: [app('v2rayng', 'v2rayNG', 'اندروید', `v2rayng://install-sub/?url=${e(SUB)}#nil`), app('hiddify', 'Hiddify', 'اندروید، iOS، ویندوز', `hiddify://import/${SUB}#nil`), app('streisand', 'Streisand', 'iOS و مک', `streisand://import/${SUB}#nil`)].map((a) => (kind === 'configs' ? { ...a, link: '' } : a)),
})
const WALLET = {
  balances: HOME.balances, currency: 'IRT', topup: true, min_topup: 50000, next_before: 3,
  rows: [
    { id: 9, delta: -150000, currency: 'IRT', balance_after: 185000, label: 'خرید سرویس یک‌ماهه 30 گیگ', at: days(-1) },
    { id: 8, delta: 300000, currency: 'IRT', balance_after: 335000, label: 'شارژ کارت به کارت', at: days(-2) },
    { id: 7, delta: -40000, currency: 'IRT', balance_after: 35000, label: 'خرید حجم اضافه', at: days(-9) },
    { id: 6, delta: 75000, currency: 'IRT', balance_after: 75000, label: 'برگشت پول سفارش ناموفق', at: days(-20) },
  ],
}
const SESSION = (scn) => ({ token: `t-${scn}`, expires_at: days(0.08), me: { id: 6123456789, first_name: 'سارا', username: 'sara' }, bot: { username: 'nil_vpn_bot', title: 'نیل VPN' }, lang: scn === 'en' ? 'en' : 'fa', features: { discounts: true }, currency: 'IRT', currency_label: 'تومان', currency_labels: { IRT: 'تومان', XTR: 'ستاره' } })

const fail = (status, error, message, extra = {}) => [status, { error, message, ...extra }]

export function data(scn, method, path, body) {
  if (scn === 'blocked') return fail(403, 'blocked', 'حساب شما مسدود است.')
  if (scn === 'join') return fail(403, 'join', 'برای استفاده از ربات، اول عضو کانال‌های زیر شوید.', { channels: [{ title: 'کانال اطلاع‌رسانی نیل', url: 'https://t.me/nil_news' }, { title: 'آموزش اتصال', url: 'https://t.me/nil_learn' }] })
  if (scn === 'old') return fail(401, 'bad_init_data', '')
  if (path === '/session') return [200, SESSION(scn)]
  const empty = scn === 'empty'
  if (scn === 'down') return fail(500, 'server_error', 'خطایی پیش آمد. کمی بعد دوباره امتحان کنید.')
  let m
  const waiting = { short: 42, rejected: 47 }[scn]
  if (path === '/home' && waiting) return [200, { ...HOME, announcement: '', services: [], trial: false, orders: [ORDERS[waiting]] }]
  if (path === '/home') return [200, empty ? { balances: [{ currency: 'IRT', amount: 0 }], services: [], orders: [], announcement: '', trial: true } : HOME]
  if (path === '/services') return [200, { services: empty ? [] : SERVICES }]
  if ((m = /^\/services\/(\d+)$/.exec(path))) {
    const s = SERVICES.find((x) => x.id === Number(m[1])) ?? SERVICES[0]
    return [200, { ...s, account: 'u_ab12cd', actions: ['connect', 'renew', 'volume', 'days', 'move'], renew: { amount: 420000, currency: 'IRT' }, extras: { currency: 'IRT', gb_price: 5000, day_price: 3000, move_fee: 10000, volume_options: [5, 10, 20, 50], day_options: [7, 15, 30, 60] }, move_locations: [{ id: 2, label: 'فنلاند' }, { id: 3, label: 'هلند' }] }]
  }
  if (/^\/services\/\d+\/connect$/.test(path)) return [200, connect(scn === 'configs' ? 'configs' : scn === 'none' ? 'none' : 'page')]
  if (path === '/catalog') return [200, CATALOG]
  if (path.startsWith('/orders?') || (path === '/orders' && method === 'GET')) return [200, { orders: empty ? [] : [ORDERS[43], ORDERS[41], ORDERS[45], ORDERS[46], ORDERS[48]], next_before: 0 }]
  if (path === '/orders') return [200, { order: ORDERS[41] }]
  if ((m = /^\/orders\/(\d+)$/.exec(path))) return [200, { order: ORDERS[m[1]] ?? ORDERS[41] }]
  if ((m = /^\/orders\/(\d+)\/pay$/.exec(path))) {
    const o = ORDERS[m[1]]
    if (body.method_id === 'wallet') return [200, { type: 'done', result: 'done', order: ORDERS[45] }]
    if (body.method_id === 'stars') return [200, { type: 'invoice_url', order: o, payment_id: 8, invoice_url: 'https://t.me/$abc' }]
    return [200, { type: 'card', order: { ...o, code: 'K7M2QF', payment: pay() }, card: { payment_id: 7, code: 'K7M2QF', number: '6037991234567890', holder: 'مریم احمدی', bank: 'بانک ملی', amount: o.amount, currency: 'IRT', deadline: days(0.04) } }]
  }
  if (/^\/orders\/\d+\/code$/.test(path)) return fail(422, 'code_invalid', 'این کد تخفیف معتبر نیست.')
  if (/receipt$/.test(path)) return [200, { order: ORDERS[43] }]
  if (path.startsWith('/wallet')) return [200, empty ? { ...WALLET, balances: [{ currency: 'IRT', amount: 0 }], rows: [], next_before: 0 } : WALLET]
  if (path === '/trial') return [200, { service: SERVICES[0] }]
  return fail(404, 'not_found', 'پیدا نشد.')
}
