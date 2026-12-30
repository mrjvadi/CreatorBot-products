// What to photograph: a scenario of the mock and the taps that lead there.
const tap = (t) => ['click', t]
const service = [tap('سرویس‌ها'), tap('سه‌ماهه 60')]
const orders = [tap('سفارش‌ها')]
const PAGES = [
  { name: '01-home' },
  { name: '02-services', steps: [tap('سرویس‌ها')] },
  { name: '03-service', steps: service },
  { name: '04-connect', steps: [...service, tap('اتصال به سرویس')] },
  { name: '05-connect-apps', steps: [...service, tap('اتصال به سرویس'), tap('Hiddify'), ['bottom']] },
  { name: '06-connect-configs', scn: 'configs', steps: [...service, tap('اتصال به سرویس'), tap('نمایش QR برای DE-1')] },
  { name: '07-volume', steps: [...service, tap('خرید حجم اضافه')] },
  { name: '08-move', steps: [...service, tap('تغییر لوکیشن')] },
  { name: '09-buy', steps: [tap('خرید')] },
  { name: '10-custom', steps: [tap('خرید'), tap('پلن دلخواه')] },
  { name: '11-payment', steps: [tap('خرید'), tap('ادامه و پرداخت')] },
  { name: '12-short', scn: 'short', steps: [tap('منتظر پرداخت')] },
  { name: '12b-code-error', scn: 'short', steps: [tap('منتظر پرداخت'), tap('کد تخفیف دارم'), ['type', 'OFF50'], tap('اعمال')] },
  { name: '12c-rejected', scn: 'rejected', steps: [tap('رسید رد شد'), tap('لغو سفارش')] },
  { name: '13-card', steps: [tap('خرید'), tap('ادامه و پرداخت'), tap('کارت به کارت'), tap('پرداخت 150')] },
  { name: '14-receipt', steps: [tap('خرید'), tap('ادامه و پرداخت'), tap('کارت به کارت'), tap('پرداخت 150'), ['file'], ['bottom']] },
  { name: '15-checking', steps: [tap('در حال بررسی')] },
  { name: '16-done', steps: [tap('خرید'), tap('ادامه و پرداخت'), tap('پرداخت 150')] },
  { name: '17-orders', steps: orders },
  { name: '18-refunded', steps: [...orders, tap('برگشت به کیف پول')] },
  { name: '19-wallet', steps: [tap('کیف پول')] },
  { name: '20-topup', steps: [tap('کیف پول'), tap('شارژ کیف پول')] },
  { name: '21-empty-home', scn: 'empty' },
  { name: '22-empty-services', scn: 'empty', steps: [tap('سرویس‌ها')] },
  { name: '23-empty-wallet', scn: 'empty', steps: [tap('کیف پول')] },
  { name: '24-error', scn: 'down' },
  { name: '25-loading', scn: 'slow' },
  { name: '26-blocked', scn: 'blocked' },
  { name: '27-join', scn: 'join' },
  { name: '28-expired', scn: 'old' },
  { name: '29-outside', outside: true },
  { name: '30-english', scn: 'en' },
]
export const SHOTS = PAGES.filter((p) => !p.skip).flatMap((p) => [
  { ...p, width: 390, height: 844, theme: 'light' },
  { ...p, width: 390, height: 844, theme: 'dark' },
  { ...p, width: 360, height: 740, theme: 'light' },
  { ...p, width: 360, height: 740, theme: 'dark' },
])
