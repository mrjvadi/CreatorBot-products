// Sample sub groups for the fixture server (internal/web/api_subs.go shapes).
const GIB = 1024 ** 3
const line = (config_id, panel_id, panel, inbound_name, remark, address, extra = {}) =>
  ({ config_id, inbound: inbound_name, host_id: remark ? config_id * 100 + address.length : null, panel_id, panel, inbound_name, remark, address, protocol: 'vless', off: false, one_only: false, ...extra })

const choices = [
  line(1, 1, 'آلمان ۱ — مرزبان', 'VLESS TCP REALITY', '', ''),
  line(1, 1, 'آلمان ۱ — مرزبان', 'VLESS TCP REALITY', 'آلمان ⚡ مستقیم', 'de1.example.ir'),
  line(1, 1, 'آلمان ۱ — مرزبان', 'VLESS TCP REALITY', 'آلمان پشت CDN', 'cdn.shop-vpn.example.ir'),
  line(2, 1, 'آلمان ۱ — مرزبان', 'TROJAN WS', 'آلمان وب‌سوکت', 'ws.de1.example.ir'),
  line(3, 2, 'هلند — مرزنشین', 'vless-grpc', 'هلند سریع', 'nl1.example.ir'),
  line(3, 2, 'هلند — مرزنشین', 'vless-grpc', 'هلند پشتیبان', 'nl2.example.ir', { off: true }),
  line(5, 4, 'فنلاند — پاسارگاد', 'reality', 'فنلاند گیمینگ', 'fi.example.ir'),
]
const item = (i) => ({ config_id: choices[i].config_id, inbound: choices[i].inbound, host_id: choices[i].host_id })

let subs = [
  { id: 1, name: 'ویژه', enabled: true, items: [item(1), item(4), item(6), item(2), item(3)], product_ids: [3, 4], services: 2 },
  { id: 2, name: 'معمولی', enabled: true, items: [item(1), item(4), item(0)], product_ids: [1], services: 0 },
  { id: 3, name: 'آزمایشی', enabled: false, items: [], product_ids: [], services: 0 },
]
const titles = ['پایه ۱۰ گیگ — ۳۰ روزه', 'اقتصادی ۲۰ گیگ — ۳۰ روزه', 'محبوب ۵۰ گیگ — ۳۰ روزه', 'حرفه‌ای ۱۰۰ گیگ — ۳۰ روزه', 'نامحدود ۳۰ روزه']
const shown = (text, enabled = true) => ({ config_id: 0, inbound: '', host_id: null, info: { text, enabled } })
subs[0].items.unshift(shown('👤 {USERNAME}'), shown('📊 مصرف: {DATA_USAGE} از {DATA_LIMIT}'), shown('⏳ مانده: {DAYS_LEFT} روز'))
subs[0].items.push(shown('📣 پشتیبانی: @shop_support', false))
// what the Go renderer would list for the sample customer
const sample = { USERNAME: 'ali_1234', DATA_USAGE: '3.2 GB', DATA_LIMIT: '10 GB', DATA_LEFT: '6.8 GB', USAGE_PERCENTAGE: '32%', DAYS_LEFT: '12', TIME_LEFT: '12d 5h', EXPIRE_DATE: '2027-01-08', JALALI_EXPIRE_DATE: '1405-10-18', STATUS_EMOJI: '✅' }
const preview = ({ texts }) => ({ lines: texts.map((text) => ({ name: text.replace(/\{(\w+)\}/g, (all, k) => mark(text, sample[k] ?? all)), error: '' })) })
// as hostline does: a number inside a right-to-left text keeps its own order
const mark = (text, v) => (/[\u0600-\u06FF]/.test(text) && /^\d/.test(v) ? '\u200e' + v : v)
const data = () => ({
  subs, choices, on: !process.env.SUBS_OFF, info_on: true,
  products: titles.map((title, i) => ({ id: i + 1, title, sub_id: subs.find((s) => s.product_ids.includes(i + 1))?.id ?? 0 })),
})

/** The sub card of a service's page. The service's used volume is the sum of
 * its accounts, and no single panel's live numbers are shown for it. */
export const sharedUsed = () => serviceSub().accounts.reduce((sum, a) => sum + a.used_bytes, 0)
export const serviceSub = (choice = null) => ({
  choice, options: subs.map((s) => ({ id: s.id, name: s.name })),
  accounts: [
    { panel_id: 1, panel: 'آلمان ۱ — مرزبان', username: 'u_8fkd21qa', state: 'ok', used_bytes: 0.8 * GIB, error: '' },
    { panel_id: 2, panel: 'هلند — مرزنشین', username: 'u_8fkd21qa', state: 'error', used_bytes: 0.4 * GIB, error: 'unavailable' },
    { panel_id: 4, panel: 'فنلاند — پاسارگاد', username: 'u_8fkd21qa_3b9a01fe', state: 'pending', used_bytes: 0, error: '' },
  ],
})

export async function subsApi(method, p, send, body) {
  if (p === '/api/subs' && method === 'GET') return send(data())
  if (p === '/api/subs/info') return send(preview(await body()))
  const m = p.match(/^\/api\/subs(?:\/(\d+))?$/)
  if (m) {
    if (method === 'DELETE') {
      const s = subs.find((x) => x.id === Number(m[1]))
      if (s.product_ids.length || s.services) return send({ code: 'in_use', error: 'این ساب هنوز در استفاده است. اول آن را از محصول‌ها و سرویس‌ها بردارید.' }, 409)
      subs = subs.filter((x) => x !== s)
    } else {
      const b = await body(), id = Number(m[1]) || Math.max(...subs.map((s) => s.id)) + 1
      const next = { id, services: 0, ...subs.find((s) => s.id === id), ...b }
      subs = [...subs.filter((s) => s.id !== id), next].sort((a, b) => a.id - b.id)
    }
    return send(data())
  }
  const s = p.match(/^\/api\/services\/(\d+)\/sub$/)
  if (s) return send(serviceSub((await body()).sub_id))
  return false
}
