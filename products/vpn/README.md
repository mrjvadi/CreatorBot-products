# vpn — ربات فروش VPN

ربات اجاره‌ای که مشتری با آن از پنل‌های VPN خودش اشتراک می‌فروشد: کاربر لوکیشن و
محصول را انتخاب می‌کند، پرداخت می‌کند و کانفیگ روی پنل ساخته می‌شود. مشخصات و
مرحله‌ها: `SPEC.md`؛ قانون‌های کد: `rules/25-code-quality.md`.

## نکتهٔ حقوقی (clean-room)

پروژهٔ mirzabot زیر AGPL-3.0 با شرط‌های اضافه است. **هیچ کدی، متنی یا ساختار
دیتابیسی از آن خوانده، کپی یا ترجمه نشده است.** فقط فهرست قابلیت‌ها الهام بود؛
طراحی، کد و متن‌های فارسی این ماژول از خودمان است. درایورهای پنل از کد قدیمی
خودمان (`CreatorBotV3/shared/pkg/adapters`) بازنویسی شده‌اند و رفتار هر پنل از
مستندات و سورس عمومیِ خود آن پنل‌ها تأیید شده است. کسی نباید سورس mirzabot را در
این ماژول باز کند یا بچسباند.

## وضعیت

مرحلهٔ P1، گام ۳: **ربات تلگرام + پول + سرویس‌ها** (روی گام ۱ درایورهای پنل و گام ۲ داده و
کاتالوگ). ربات: خرید، «سرویس‌های من»، کیف پول، تأیید رسید؛ jobها: همگام‌سازی مصرف، یادآوری،
غیرفعال‌سازی و حذف؛ API مدیریت: کاربران، سرویس‌ها، سفارش‌ها، صف پرداخت و تنظیم کیف پول.
رابط وب در `web/` است (خروجی در `internal/web/dist`).

متغیرهای محیطی: `VPN_POSTGRES_DSN` (نقش `vpn_app`) و `VPN_ENCRYPTION_KEY` (۶۴ هگز؛
بدون آن ذخیرهٔ اطلاعات پنل رد می‌شود، هرگز بدون رمز ذخیره نمی‌شود).
`vpnd migrate` مهاجرت‌ها را اجرا می‌کند.

## ساختار

```
cmd/vpnd/                  main (kit/run) و serve.go
migrations/                0001_vpn.sql، 0002_money.sql (کیف پول، رسید، حافظهٔ یادآوری)، …، 0005_sales.sql (تنظیمات فروش)، …، 0009_configs.sql (کانفیگ‌ها و هاست‌ها)؛ RLS، فقط افزودنی
internal/pricing/          تنها جای محاسبهٔ قیمت (خالص)
internal/plantemplate/     فهرست ثابت قالب پلن‌ها
internal/sales/            جریان‌های سفارش: خرید/تمدید/حجم/روز/تغییر لوکیشن، پرداخت، ساخت حساب بی‌تکرار (V2)، بازپرداخت (V3)
internal/jobs/             همگام‌سازی مصرف (V6)، یادآوری، غیرفعال‌سازی و حذف با ساعت تزریقی
internal/bot/              ربات مشتری و دکمه‌های تأیید/رد مدیر؛ StarsSink؛ QR خالص Go
internal/texts/            متن‌ها و قالب‌بندی فارسی (پول، حجم، روز)
internal/admin/            دسترسی‌های مدیر (قاعدهٔ kit/admins)
internal/naming/           الگوی نام کاربری، برچسب بدون ایموجی
internal/settings/         فهرست تنظیمات مجاز + مرز و پیش‌فرض
internal/store/            Postgres: پنل‌ها (رمزشده)، کاتالوگ، موجودی دستی (SKIP LOCKED)، ممیزی
internal/inventory/        خواندن اینباند/گروه/سرویس‌های پنل و ثبت آن‌ها به‌صورت کانفیگ
internal/hostline/         هاست‌های خودمان: بازنویسی خط کانفیگ و پیش‌نمایش (خالص)
internal/connect/          پنل ذخیره‌شده ← درایور زنده (تنها جایی که رمزها باز می‌شوند)
internal/health/           بررسی سلامت پنل‌ها با backoff (V1: پنل ناسالم فروخته نمی‌شود)
internal/webapp/           پنل وب مشتری (Mini App) روی آدرس عمومی ربات: `/app/` و `/app/api`
internal/web/              API پنل مدیریت (پیام‌های فارسی، رمزها فقط‌نوشتنی)
internal/panel/            رابط Panel، خطاهای نوع‌دار، Config
internal/panel/rest/       کلاینت HTTP مشترک: timeout، کش توکن، لاگین دوباره روی 401، پاک‌سازی رمز
internal/panel/registry/   New(cfg) بر اساس kind
internal/panel/marzfam/    بخش مشترک Marzban و Pasarguard
internal/panel/marzban/ marzneshin/ pasarguard/ xui/ hiddify/   درایورها
internal/panel/manual/     موجودی کانفیگ آماده، بدون پنل راه دور
internal/panel/fake/       پنل درون‌حافظه برای تست بخش‌های دیگر
internal/panel/paneltest/  سرورهای شبیه‌ساز هر پنل + قرارداد مشترک تست
```

## درایورها

| kind | `Inbounds` در Config (کانفیگ‌هایی که حساب به آن‌ها می‌پیوندد) | نکته |
|---|---|---|
| `marzban` | پروتکل یا «پروتکل/تگ» (پیش‌فرض `vless`) | `/api/admin/token`، `/api/user`، `GET /api/inbounds` |
| `marzneshin` | شناسهٔ سرویس‌ها | `/api/admins/token`، `/api/users`، `/api/services` |
| `pasarguard` | شناسهٔ گروه‌ها | خانوادهٔ Marzban؛ `group_ids`، `GET /api/groups` و در صورت دسترسی `GET /api/cores` |
| `xui` | شناسهٔ inboundها؛ نسخه‌های قدیمی فقط یکی | 3x-ui (Sanaei)؛ چند اینباند با `clients/add` و `attach`؛ حساب نیمه‌کاره حذف می‌شود |
| `hiddify` | — (یک کانفیگ) | `BaseURL` شامل مسیر ادمین، `Token` = API key؛ انقضا روزانه و به سمت بالا گرد می‌شود |
| `manual` | — (یک کانفیگ) | موجودی کانفیگ؛ `registry.WithStock(...)` |

## کانفیگ‌ها و هاست‌ها (`SPEC-CONFIGS.md`)

- هر اینباند/گروه/سرویس پنل یک «کانفیگ» است؛ لوکیشن و دسته‌بندی روی خود کانفیگ تعیین می‌شود
  (صفحهٔ `#/configs`). فرم پنل دیگر اینباند نمی‌پرسد. کانفیگ تازه خاموش می‌آید.
- انتخاب محل ساخت حساب فقط در `internal/sales/choose.go` است.
- هاست‌ها فقط در پایگاه دادهٔ خود ماست (`config_hosts`)؛ در هیچ پنلی خوانده یا نوشته نمی‌شوند.
  هنگام تحویل و در فید، برای هر اینباند یک خط پنل پایه می‌شود و به‌ازای هر هاست روشن یک خط
  ساخته می‌شود. خطی که به اینباندی قابل انتساب نباشد دست نمی‌خورد. وقتی هاست روشن هست لینک
  اشتراک پنل داده نمی‌شود (صفحهٔ خودمان یا خود کانفیگ‌ها).
- ربات نسخهٔ قدیمی روی همان دیتابیس: `panels.inbounds` و `location_panels` از روی کانفیگ‌ها
  نوشته می‌شوند و هیچ اینباندی برای لوکیشنی که به آن داده نشده نام برده نمی‌شود.

قرارداد مشترک: هر خطا یکی از `ErrNotFound`، `ErrExists`، `ErrAuth`،
`ErrRejected`، `ErrUnavailable`، `ErrOutOfStock` را wrap می‌کند؛ هیچ خطا یا لاگی
رمز، توکن یا API key را ندارد (تست `NoLeaks`).

### اتصال به 3x-ui (و پنل‌های هم‌خانواده)

- **توکن API**: `Config.Token` → هدر `Authorization: Bearer <token>` و بدون login؛ اگر خالی باشد
  `Username`/`Password` (login فرم، در صورت رد با 400/415 تکرار با JSON، تازه‌سازی سشن روی 401/404).
  پنل‌های جدید برای درخواست‌های ناامن با سشن، `X-CSRF-Token` می‌خواهند؛ درایور آن را از `GET /csrf-token`
  (در صورت وجود) برمی‌دارد. توکن، رمز و مسیر وب هرگز در لاگ/خطا/پاسخ نمی‌آیند.
- **مسیر وب** جدا از آدرس: `Config.WebBasePath` (مثل `/FhW9…/`)؛ آدرس نهایی = `BaseURL` + مسیر.
  آدرس اشتراک جدا: `Config.SubBaseURL`؛ گواهی خودامضا: `Config.InsecureTLS`.
- **API قدیم و جدید**: ابتدا مسیرهای کلاسیک `inbounds/addClient`، `updateClient/{id}`، `{id}/delClientByEmail/{email}`؛
  اگر پنل روی آن‌ها 404 بدهد، یک‌بار به مسیرهای تازهٔ `/panel/api/clients/add`، `update/{email}`، `del/{email}` می‌رود و آن را
  به‌خاطر می‌سپارد. `settings` در فهرست اینباند هم رشته (قدیم) و هم شیء (جدید) خوانده می‌شود.
  محدودیت: ریست ترافیک اول مسیر کلاسیک `…/resetClientTraffic/{email}` را می‌زند و اگر نبود، مسیر جدید `…/clients/resetTraffic/{email}` را؛
  و مسیرهای جدید فقط با شبیه‌ساز (`paneltest.XUI{Modern:true}`) و مستندات تأیید شده‌اند، نه با 3x-ui زنده.
- **تست اتصال** (`POST /api/panels/test`، فقط ادمین پنل‌ها، ممیزی‌شده، بدون اکو راز): login/توکن + فهرست اینباند با فرمِ
  ذخیره‌نشده یا پنل ذخیره‌شده (`panel_id`، راز تایپ‌شده روی ذخیره‌شده غلبه دارد). کد تشخیص: `ok`، `bad_address`، `tls`،
  `bad_path`، `auth`، `no_inbounds`، `unexpected` (و برای انواع دیگر `no_credentials`، `bad_inbounds`) + پیام فارسی + فهرست
  اینباند برای انتخاب. اجرای `xui.Probe` در `internal/panel/xui/probe.go`.
- پنل‌های فروشگاهیِ مشتق از 3x-ui که همان API را می‌دهند (مثل RedLinePanel) با همین درایور کار می‌کنند؛ فقط از روی توضیح
  عمومی/README آن‌ها و بدون استفاده از کدشان (`SPEC-REDLINE-IDEAS.md`).
- یادآورها (۳ روز مانده / ۸۵٪ حجم) دکمهٔ «♻️ تمدید» دارند که همان جریان `m:r:<id>` «سرویس‌های من» را باز می‌کند.

منابع (بررسی‌شده ۲۰۲۶-۱۲-۲۰):
[API مرجع](https://docs.sanaei.dev/docs/reference/api/) ·
[احراز هویت](https://docs.sanaei.dev/docs/reference/api/authentication/) ·
[Inbounds](https://docs.sanaei.dev/docs/reference/api/inbounds/) ·
[Clients](https://docs.sanaei.dev/docs/reference/api/clients/) ·
[issue #5440 (توکن، `x-ui setting -getApiToken`، `/panel/api/openapi.json`)](https://github.com/MHSanaei/3x-ui/issues/5440) ·
[مخزن 3x-ui](https://github.com/MHSanaei/3x-ui)

## ابزارهای قدرتی اشتراک‌ها (بستهٔ W1 از `SPEC-WEB-V2.md`)

صفحهٔ «سرویس‌ها» در پنل وب: فیلتر (فعال، منقضی، حجم‌تمام، رو به پایان ≤۳ روز یا ≥۸۰٪، غیرفعال، آنلاین، هرگز وصل نشده)،
جستجوی شناسه/نام اکانت/@کاربر/یادداشت، مرتب‌سازی، صفحه‌بندی، کارت در موبایل، کارهای گروهی (روشن/خاموش، افزودن گیگ،
افزودن روز، پیام، حذف) با پیش‌نمایش تعداد و یک خط ممیزی برای هر مورد، صفحهٔ جزئیات هر سرویس (مصرف، روز مانده،
آخرین اتصال، آدرس‌های متصل، لینک + QR، تمدید با پلن، افزودن/کم‌کردن گیگ، افزودن روز، صفر کردن مصرف، لینک تازه،
محدودیت دستگاه، پیام، یادداشت، حذف با گزینهٔ «روی پنل هم»)، تاریخچهٔ فعالیت از گزارش تغییرات، درون‌ریزی CSV/JSON
(پیش‌نمایش سپس اعمال) و خروجی CSV. دادن سرویس دستی به مشتری (با «شروع از اولین اتصال») از صفحهٔ مشتری.

### مسیرهای API (همه فقط برای مدیر با دسترسی `users`، همه ممیزی‌شده؛ `internal/web/api_services.go`)

| مسیر | کار |
|---|---|
| `GET /api/services?state=&q=&sort=&panel=&user=&page=&per=&counts=1` | فهرست + `total` + `panels[].caps` (+ `counts` برای چیپ‌ها) |
| `GET /api/services/{id}` | جزئیات + لینک + وضعیت زندهٔ پنل (`live`) + تاریخچه |
| `GET /api/services/{id}/qr` | QR لینک اشتراک (PNG) |
| `POST /api/services/{id}/action` | یک کار: `enable disable add_gb reduce_gb add_days reset_usage revoke_sub clear_ips device_limit note delete message renew` |
| `POST /api/services/bulk` | همان کار روی `ids` (≤۵۰۰) یا `match` (فیلتر)؛ `dry_run` فقط می‌شمارد؛ نتیجهٔ هر مورد جدا |
| `POST /api/services/import` | `{format: csv|json, text, apply}`؛ بدون `apply` فقط پیش‌نمایش |
| `GET /api/services/export` | CSV (بدون لینک اشتراک؛ سلول‌های فرمول‌مانند خنثی می‌شوند) |
| `POST /api/users/{id}/services` | دادن سرویس بدون خرید؛ `on_hold` و `key` |

قاعده‌ها: کارهایی که حجم/زمان را جابه‌جا می‌کنند (`add_gb reduce_gb add_days renew`) کلید یکتا (`key`) می‌خواهند؛
تکرار همان کلید برای همان سرویس هیچ تغییری نمی‌دهد (جدول `service_actions`، کلید بعد از شکست آزاد می‌شود).
تغییر اول روی پنل اعمال می‌شود و بعد در رکورد ما (کاهش اول در رکورد ما، همگام‌سازی V6 را دوباره بالا می‌برد).
اگر نوع پنل از کاری پشتیبانی نکند نتیجه `unsupported` است و رابط دکمه را اصلاً نشان نمی‌دهد (`panel.Caps`).

### قابلیت‌های هر درایور (`panel.CapsFor`، با تست تطبیق با خود درایور)

| kind | آنلاین/آخرین اتصال | آدرس‌های متصل | پاک‌کردن آدرس | محدودیت دستگاه | شروع از اولین اتصال | لینک تازه |
|---|---|---|---|---|---|---|
| marzban | ✓ `online_at` | ✗ | ✗ | ✗ | ✓ `on_hold` + `on_hold_expire_duration` | ✓ `POST /api/user/{u}/revoke_sub` |
| marzneshin | ✓ `online_at` | ✗ | ✗ | ✗ | ✓ `expire_strategy=start_on_first_use` + `usage_duration` | ✓ `POST /api/users/{u}/revoke_sub` |
| pasarguard | ✓ `online_at` (خانوادهٔ Marzban) | ✗ (فقط API نود) | ✗ | ✗ | ✓ `on_hold` | ✓ `revoke_sub` |
| xui (3x-ui) | ✓ `clientStats[].lastOnline` | ✓ `POST /panel/api/inbounds/clientIps/{email}` | ✓ `…/clearClientIps/{email}` | ✓ `limitIp` | ✓ `expiryTime` منفی (مدت به میلی‌ثانیه) | ✗ |
| hiddify | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| manual | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |

برای hiddify مستندات رسمیِ API فیلد آخرین اتصال، آدرس یا محدودیت را فهرست نمی‌کند؛ تا تأیید با پنل زنده، همه `false`.
اگر پنل 3x-ui جدید این مسیرها را زیر `/panel/api/clients/*` برده باشد، درایور فعلاً فقط مسیر کلاسیک را می‌زند
(آدرس/پاک‌کردن آدرس روی آن پنل خطای `ErrNotFound` می‌دهد؛ تأیید با پنل زنده باقی است).

منابع (بررسی‌شده ۲۰۲۶-۱۲-۲۰):
[Marzban user model (`online_at`, `on_hold_expire_duration`, status `on_hold`)](https://github.com/Gozargah/Marzban/blob/master/app/models/user.py) ·
[Marzneshin routes (`revoke_sub`, `reset`, `enable`, `disable`)](https://github.com/marzneshin/marzneshin/blob/master/app/routes/user.py) ·
[Marzneshin model (`online_at`, `expire_strategy`, `usage_duration`)](https://github.com/marzneshin/marzneshin/blob/master/app/models/user.py) ·
[PasarGuard docs: users, on hold, revoke subscription](https://docs.pasarguard.org/en/panel/users/) ·
[3x-ui API: clients (`limitIp`, `expiryTime` منفی، `lastOnline`)](https://docs.sanaei.dev/docs/reference/api/clients/) ·
[3x-ui API: inbounds (`trafficSnapshot`، `lastOnline`)](https://docs.sanaei.dev/docs/reference/api/inbounds/) ·
[threexui-rs: مسیرهای `clientIps`، `clearClientIps`، `onlines`، `lastOnline`](https://docs.rs/crate/threexui-rs/2.9.4/source/src/api/inbounds.rs) ·
[Hiddify API guide (فیلدهای کاربر فهرست نشده)](https://hiddify.com/manager/contribution/How-to-use-API-in-HiddifyManager-project)

## تنظیمات فروش (W3a از `SPEC-W3.md`)

جدول‌های تازه (مهاجرت `0005_sales.sql`، همه با RLS اجباری):

| جدول | کار |
|---|---|
| `discount_codes` | کد تخفیف (حروف بزرگ؛ درصد یا مبلغ؛ سقف کل و هر نفر؛ حداقل سفارش؛ انقضا) |
| `discount_uses` | هر استفادهٔ رزروشده به ازای سفارش؛ `released_at` یعنی پس داده شد |
| `trial_claims` | تست رایگان در حال ساخت یا ساخته‌شده؛ ادعای ناموفق پاک می‌شود |
| `referral_rewards` | پاداش دعوت، حداکثر یکی به ازای سفارش، با مقدار برگشتی |

ستون‌های تازه: `orders.base_minor/discount_minor/discount_code_id/discount_code`،
`services.is_trial/custom_gb/custom_days`، `users.invited_by`.

تنظیمات (جدول `settings`؛ در فهرست عمومی تنظیمات نیستند و API خودشان را دارند):

| کلید | پیش‌فرض |
|---|---|
| `custom_on`، `custom_gb_price`، `custom_day_price` | ۰ (خاموش تا وقتی هر دو قیمت > ۰) |
| `custom_gb_min/max`، `custom_days_min/max` | ۱/۲۰۰ و ۱/۱۸۰ |
| `trial_on`، `trial_mb`، `trial_hours` | ۰ (خاموش تا وقتی حجم و ساعت > ۰) |
| `trial_per_user`، `trial_location` | ۱ و ۰ (اولین لوکیشن قابل فروش) |
| `referral_on`، `referral_percent` (۰ تا ۵۰) | ۰ |

API: `/api/discounts` (CRUD، دسترسی `catalog`)، `/api/plan-templates` و `…/import` (`catalog`)،
`/api/sales/custom|trial|referral` (`settings`)، `/api/sales/referral/totals` (`payments`).

قاعده‌ها:

- کد تخفیف فقط برای خرید، تمدید و پلن دلخواه است. زدن کد، سفارش قبلی را لغو و سفارش تازه
  می‌سازد و استفاده در همان تراکنش زیر قفل ردیف کد رزرو می‌شود. سفارش لغو، رد یا
  بازپرداخت‌شده آن را پس می‌دهد؛ سفارش پرداخت‌نشدهٔ بدون رسید بعد از ۲ ساعت لغو می‌شود.
- تست رایگان تمدید و افزایش نمی‌پذیرد، در درآمد نیست و یک روز بعد از پایان حذف می‌شود.
  تست و پلن دلخواه روی پنل `manual` ساخته نمی‌شوند.
- پاداش دعوت داخل همان تراکنشِ تحویل سفارش واریز می‌شود. در دفتر کیف پول با دلیل
  `topup` و مرجع `referral:<order>` ثبت می‌شود و برگشت آن `purchase` با `referral-reversal:<order>`
  است (قید دلیلِ دفتر فقط‌افزودنی است).

## پنل وب فروش، اعضا و پیام همگانی (W3b از `SPEC-W3.md`)

- «فروش و پلن‌ها» (`/#/sales/…`): پلن‌ها (+ «از قالب آماده» با پیش‌نمایش قیمت؛ `/#/products` همین تب است)، پلن دلخواه،
  کد تخفیف، تست رایگان، دعوت دوستان (+ جمع پاداش و دعوت‌کنندگان، دسترسی `payments`) و روش‌های پرداخت
  (کارت، ستاره، کمترین شارژ؛ دیگر در «تنظیمات» نیستند).
- کاربران: آخرین بازدید، دعوت‌کننده، بلاک‌کردن ربات. سفارش‌ها: بخش «منتظر اقدام» بالا (رسید منتظر تصمیم، پرداخت‌شدهٔ
  ساخته‌نشده؛ `GET /api/orders?queue=1`)، قیمت پایه/تخفیف/کد روی سفارش. سرویس تست نشان «تست» دارد.
- مهاجرت `0006_members_broadcast.sql`: `users.last_seen_at/bot_blocked_at`، `broadcasts`، `broadcast_recipients`، `code_tries`.

### پیام همگانی

موتور مشترک `products/kit/broadcast` (`Feed`)؛ مخاطب‌ها و قواعد فروشگاه در `internal/announce`.
مخاطب: `all`، `active`، `expired`، `never` (مسدودشده‌ها و کسانی که ربات را بلاک کرده‌اند هیچ‌وقت؛ تست رایگان خرید نیست).
گیرنده‌ها حین ارسال به ترتیب شناسه خوانده می‌شوند. قاعده‌ها:

- هر نفر پیش از ارسال در دیتابیس برداشته می‌شود؛ آنچه بعد از قطع‌شدن نامشخص بماند «نامشخص» شمرده و دوباره ارسال نمی‌شود.
  خطای شبکه و 5xx هم «نامشخص» است.
- حداکثر ۲۰ پیام در ثانیه؛ `retry_after` رعایت می‌شود (بعد از ری‌استارت هم)؛ ۴۰۳ کاربر را علامت می‌زند.
- فقط یک ارسال در حال اجرا به ازای نمونه؛ توقف، ادامه و لغو. ۱۰ پاسخ نامشخص پشت‌سرهم یا رد شدن توکن، ارسال را متوقف می‌کند.
- متن، کپی یا فوروارد پیامی که مدیر به ربات می‌فرستد؛ سنجاق، حذف خودکار (تا ۴۸ ساعت) و حذف پیام‌های فرستاده‌شده.

مهاجرت `0011_broadcast_feed.sql`: جدول‌های `posts` و `broadcast_messages`. جدول‌های قبلی می‌مانند و با تریگر
همگام‌اند: ارسالِ نیمه‌کارهٔ نسخهٔ قبل با فهرست گیرندهٔ خودش ادامه پیدا می‌کند و اگر به نسخهٔ قبل برگردیم هیچ‌کس
دوباره پیام نمی‌گیرد. ارسال‌های تازهٔ این نسخه را نسخهٔ قبل نه می‌بیند و نه می‌فرستد.

| مسیر (دسترسی `users`) | کار |
|---|---|
| `GET /api/broadcasts` | فهرست با پیشرفت + تعداد هر مخاطب |
| `POST /api/broadcasts/preview` | ارسال متن فقط به همان مدیر |
| `POST /api/broadcasts` | شروع متن؛ `key` یکتا (تکرار درخواست دوباره نمی‌فرستد) |
| `POST /api/broadcasts/draft` | کپی یا فوروارد؛ پیام از خود ربات گرفته می‌شود (۱۰ دقیقه) |
| `POST /api/broadcasts/{id}/confirm\|pause\|resume\|cancel\|delete-messages` | |

قاعده‌های دیگر: بعد از ۵ کد تخفیف نادرست در ۱۰ دقیقه، کد بعدی بررسی نمی‌شود. `PUT /api/settings` کلیدهای فروش را
رد می‌کند (فقط `/api/sales/*`). در دفتر کیف پولِ API دلیل پاداش دعوت `referral_reward` و برگشت آن `referral_reversal` است.

## امنیت و نگهداری (بستهٔ W4، قواعد و تست‌ها در `SPEC-W4.md`)

- **ورود:** فقط از پنل اصلی پلتفرم؛ این محصول رمز و ورود دومرحله‌ای ندارد.
- **مدیر فقط‌مشاهده:** `admins.read_only`؛ همهٔ مسیرهای غیر GET و دکمهٔ رسیدها در ربات رد می‌شوند.
- **توکن API:** فقط هش SHA-256 ذخیره می‌شود؛ اختیار مؤثر = توکن ∩ دسترسی فعلی سازنده.
  `/api/v1/…` فقط با `VPN_PUBLIC_API=1` به‌همراه `PRODUCT_PUBLIC_ADDR` و `PRODUCT_PUBLIC_URL` روی
  شنوندهٔ عمومی است و فقط مسیرهای فهرست‌شده در `internal/web/public_api.go` را دارد.
- **پشتیبان:** فقط مالک؛ gzip JSON رمزشده با `age` (بازکردن: `age -d -o shop.json.gz file.age`).
  در فایل نیست: اعتبارنامه و آدرس پنل‌ها، لینک اشتراک و توکن صفحه، کانفیگ‌های آماده، توکن‌های API
  و خود عبارت رمز. ارسال خودکار هر N ساعت به گفت‌وگوی مالک (سقف ۱۶ مگابایت). بازگردانی ندارد.
- **آدرس جایگزین:** برای هر پنل (`link_host` و اختیاری `link_from`)؛ موقع نمایش در ربات، وب و
  فید/Clash اعمال می‌شود و چیزی در داده عوض نمی‌شود. SNI و Host دست نمی‌خورند.
- **هشدار اشتراک‌گذاری:** تنظیم `share_ip_limit`؛ فقط 3x-ui، هر ۱۵ دقیقه، حداکثر روزی یک هشدار
  برای هر سرویس؛ هیچ سرویسی خاموش نمی‌شود. فهرست IP پنل تا پاک‌شدن در خود پنل می‌ماند.
- **وضعیت زنده:** `/api/monitor` با کش ۲۰ ثانیه‌ای و یک درخواست هم‌زمان به پنل‌ها.
- **اطلاعیه، شروع کار و راهنما:** اطلاعیه در منوی اصلی ربات و صفحهٔ اشتراک؛ چک‌لیست از داده‌های
  واقعی؛ صفحهٔ راهنمای قابل جست‌وجو.

## لینک اشتراک (3x-ui و Hiddify) و حافظهٔ پشتیبان

- **قاعده:** با دامنه لینک اشتراک، بدون دامنه خود کانفیگ‌ها (`internal/delivery`؛ متن کامل در `SPEC-W4.md`).
- **ترتیب آدرس:** «آدرس اشتراک» تایپ‌شده همیشه مقدم است؛ خالی باشد درایور 3x-ui آن را از
  `POST /panel/api/setting/defaultSettings` (قدیمی‌تر: `/panel/setting/defaultSettings`) می‌خواند و
  ۵ دقیقه نگه می‌دارد (خطا: ۱ دقیقه؛ هیچ‌وقت فروش را خراب نمی‌کند). آدرسِ بدون دامنه → لینک‌های تکی از
  `GET /panel/api/clients/links/:email`. Hiddify از API مدیریت لینکی نمی‌دهد.
- **ترمیم:** همگام‌سازی مصرف، `sub_url` خالی را پر می‌کند و لینک ذخیره‌شده را عوض نمی‌کند.
- **بی‌صدا نیست:** تحویلِ بدون لینک و کانفیگ به مشتری گفته می‌شود و مدیرانِ «پنل‌ها» باخبر می‌شوند
  (هر پنل حداکثر ساعتی یک بار). فقط پنلی که هیچ‌کدام را ندارد در فهرست نشان می‌خورد (`no_links`).
- **پشتیبان:** scrypt با ضریب ۱۵ (۳۲ مگابایت)، ردیف‌ها به‌صورت جریانی، هر بار فقط یک پشتیبان، سقف
  فایل ۱۶ مگابایت. تلاش خودکارِ نیمه‌کاره (مرگ پروسه) شمرده می‌شود: بعد از ۱ ساعت، بعد ۱ روز، و
  پس از سه بار تا «ذخیره»ی دوباره متوقف می‌ماند.

## اجرا و تست

```sh
./devstack/check.sh products/vpn
```


## What a customer is given

With a domain a subscription link, without one the configs (`internal/delivery`; the rule is in `SPEC-W4.md`).

## Public subscription page (W2)

`VPN_SUBPAGE=1` plus the platform's `PRODUCT_PUBLIC_ADDR`/`PRODUCT_PUBLIC_URL` serve `/s/<token>` (branded page,
feed, Clash/Meta profile) on the public port that `edged` proxies. See `internal/subpage/README.md` for the routes,
the token rules, the exposure decision and the sources. Migration `0004_sub_page.sql`.

## پنل وب مشتری (`SPEC-WEBAPP.md`)

مشخصهٔ مسیرها و JSONها `webapp/API.md` است؛ فرانت در `webapp/` و خروجی ساخته‌شده‌اش در
`internal/webapp/dist` (داخل باینری). `internal/webapp` چیزی دربارهٔ فروش تصمیم نمی‌گیرد:
`sales`، `delivery`، `store` و جوین اجباری خود ربات (`bot.Locked`). بررسی دادهٔ ورود تلگرام،
توکن نشست ۲ ساعته و سرصفحه‌های امنیتی عمومی‌اند (`kit/miniapp`).

- **کی سرو می‌شود:** وقتی نمونه هم `PRODUCT_PUBLIC_ADDR` دارد و هم `PRODUCT_PUBLIC_URL` از نوع
  https روی دامنه (سکو آن را به نمونه می‌دهد؛ `BOTS_DOMAIN` در `.env` فقط مقدار اولین اجراست) و کلید
  `web_app` روشن است.
  بدون این‌ها دکمه‌ای نیست و همه‌چیز مثل قبل است؛ متغیر تازه‌ای لازم نیست.
- **از کجا باز می‌شود:** دکمهٔ `menu.web_app` در منوی شروع (قابل ویرایش در ویرایشگر دکمه) و دکمهٔ
  منوی چت که هر دقیقه با کلید هماهنگ می‌شود؛ دکمه‌ای که مالک جای دیگری گذاشته دست‌نخورده می‌ماند.
- **رسید:** حداکثر ۵ مگابایت، فقط jpeg/png/webp با سرآیند سالم؛ اول در چت خود مشتری فرستاده و
  سپس مثل رسید چت ثبت می‌شود. تشخیص تکراری با SHA-256 فایل است، پس همان عکسی که یک بار در چت و
  یک بار در پنل فرستاده شود تکراری شناخته نمی‌شود.
- **لبه:** مسیرهای مجاز در `edge/internal/proxy/subonly.go`؛ مسیر تازه باید آنجا هم اضافه شود.

## Languages (`kit/SPEC-LANGUAGES.md`)

`BOT_LANG` (`fa`, `en`) is the first language of a new bot; after that the setting
`bot.lang` counts (panel → Settings). With the switch `user_language` on, a
customer picks their own with `/lang` (table `bot_user_lang`, migration 0014).
Messages follow the reader's language, the panel's refusals follow the panel's
(`Accept-Language`), and the public subscription page follows the bot's.
The words are in `internal/lang/*.json`; adding a language is adding a file.
