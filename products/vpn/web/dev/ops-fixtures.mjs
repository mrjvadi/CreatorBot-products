// Fixture answers for security and operations (tokens, backup, status, banner, first steps).
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
const inDays = (d) => new Date(Date.now() + d * 86400000).toISOString()
const tokens = [
  { id: 1, name: 'سایت فروشگاه', prefix: 'vpn_8fKd21', perms: ['catalog', 'users', 'stats'], read_only: false, created_by: 111222333, created_at: ago(60 * 24 * 12), expires_at: inDays(78), last_used_at: ago(9) },
  { id: 2, name: 'گزارش شبانه', prefix: 'vpn_Qm7a0c', perms: ['stats'], read_only: true, created_by: 111222333, created_at: ago(60 * 24 * 90), expires_at: null, last_used_at: null },
]
const ep = (method, path, perm, fa, en, example = '') => ({ method, path, perm, fa, en, example })
const endpoints = [
  ep('GET', '/summary', 'stats', 'خلاصهٔ فروش و سرویس‌ها', 'Sales and service numbers'),
  ep('GET', '/users', 'users', 'فهرست مشتری‌ها', 'List customers'),
  ep('GET', '/users/{id}', 'users', 'یک مشتری با کیف پول و سرویس‌ها', 'One customer'),
  ep('GET', '/services', 'users', 'فهرست سرویس‌ها', 'List services'),
  ep('POST', '/services/{id}/action', 'users', 'افزودن حجم یا روز، خاموش و روشن', 'Change a service', '{"action":"add_days","days":30}'),
  ep('GET', '/products', 'catalog', 'فهرست محصولات', 'List products'),
]
const SCOPES = ['panels', 'catalog', 'users', 'payments', 'stats', 'settings']
const backup = { has_passphrase: true, every_hours: 24, last_sent_at: ago(60 * 5), last_error: process.env.BACKUP_ERROR || '' }
const announcement = { on: true, text: 'جمعه ساعت ۲ تا ۳ بامداد سرور آلمان به‌روزرسانی می‌شود.', until: inDays(3), shown: true }
const row = (id, name, kind, up, accounts, online, used, millis, extra = {}) => ({ id, name, kind, enabled: true, up, error: '', millis, accounts, online, used_bytes: used * 1024 ** 3, ...extra })
const monitor = () => ({
  at: ago(0),
  panels: [
    row(1, 'آلمان (Marzban)', 'marzban', true, 214, 37, 1840, 182),
    row(2, 'هلند (3x-ui)', 'xui', true, 96, 12, 612, 244),
    row(3, 'ترکیه (Marzneshin)', 'marzneshin', false, 0, null, 0, 0, { error: 'unavailable' }),
    row(4, 'کانفیگ آماده', 'manual', true, 18, null, 41, 0),
  ],
  alerts: [{ service_id: 4998, account: 'u90217331-k2f9', user_id: 90217331, addresses: 7, at: ago(140) }],
})

/** Returns false when the path is not one of these. */
export async function opsApi(method, p, send, body) {
  const get = method === 'GET'
  if (p === '/api/tokens' && get) return send({ items: tokens, base_url: 'https://shop.example.ir/api/v1', scopes: SCOPES, endpoints })
  if (p === '/api/tokens') {
    const b = await body()
    const token = { id: 9, prefix: 'vpn_Zt4b9e', created_by: 111222333, created_at: ago(0), expires_at: b.days ? inDays(b.days) : null, last_used_at: null, ...b }
    return send({ token, secret: 'vpn_Zt4b9e-EXAMPLE-ONLY-NOT-A-REAL-TOKEN' }, 201)
  }
  if (p.startsWith('/api/tokens/')) return send({ ok: true })
  if (p === '/api/backup') return send(get ? backup : { ...backup, ...(await body()), passphrase: undefined })
  if (p === '/api/monitor') return send(monitor())
  if (p === '/api/setup') return send({ done: false, steps: { panel: true, location: true, product: true, payment: false, purchase: false } })
  if (p === '/api/announcement') return send(get ? announcement : { ...(await body()), shown: true })
  return false
}
