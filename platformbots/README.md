# platformbots

کلیدهای خاموش و روشن و کاربران سه ربات خود پلتفرم (سازنده، کیف پول، تبلیغات).
طرح: `panel/SPEC-PLATFORM-BOTS.md`.

- ربات‌ها وضعیت ندارند و هر ۳۰ ثانیه پیکربندی را می‌پرسند (`svc.v1.pbot.<bot>.config`)؛
  اگر سرویس نباشد آخرین وضعیت، و پیش از اولین پاسخ پیش‌فرض‌ها (همان رفتار امروز).
- صفحه‌ها زیر `/platform-bots/<bot>/` پنل باز می‌شوند؛ فقط `PLATFORM_ADMINS`.
- کاربران «از سابقه» جدا نگه داشته می‌شوند و با اولین استفادهٔ واقعی از سابقه بیرون می‌آیند.

## ساخت
`cd web && npm run build` (خروجی در `internal/web/dist` جاسازی می‌شود)، سپس
`docker build -f platformbots/Dockerfile -t creatorbot/platformbotsd:<version> .`
یا `devstack/release/platform.sh <name> platformbotsd ...`.

## نصب
هیچ‌کدام هنوز روی سرور اجرا نشده است. همه در `/opt/creatorbot`. ترتیب:
NATS، سپس platformbots، سپس paneld، سپس ربات‌ها.

1. `natsauth` با `platform-nats` تازه دوباره اجرا شود (نقش `platformbots` و دو subject تازه
   برای سه ربات) و `cb-nats` پیکربندی را بازخوانی کند (هرگز `docker kill -s HUP`).
2. رمز را در `.env` با نام `PLATFORMBOTS_DB_PASSWORD` بگذارید (فقط حرف و رقم).

```sh
set -a; . ./.env; set +a
docker exec -i cb-postgres psql -U postgres -c 'create database platformbots'
export PRODUCT_MIGRATE_DSN="postgres://postgres:$PG_PASSWORD@postgres:5432/platformbots?sslmode=disable"
docker compose run --rm -e PRODUCT_MIGRATE_DSN -e PRODUCT_JOB=migrate -e PRODUCT_ID=platformbots -e PRODUCT_VERSION=1 platformbotsd migrate
{
  printf "\\set password '%s'\n" "$PLATFORMBOTS_DB_PASSWORD"
  echo "create role platformbots_svc login password :'password' in role platformbots_app;"
  echo "revoke connect on database platformbots from public;"
  echo "grant connect on database platformbots to platformbots_svc;"
} | docker exec -i cb-postgres psql -U postgres -v ON_ERROR_STOP=1 -d platformbots
unset PRODUCT_MIGRATE_DSN
docker compose up -d platformbotsd paneld
```

برای هر ارتقا، پیش از بالا آوردن نسخهٔ تازه همان `platformbotsd migrate` دوباره اجرا شود
(انتشار پلتفرم این migration ها را خودش اعمال نمی‌کند).

`backup.sh` پایگاه `platformbots` را اگر ساخته شده باشد خودش پشتیبان می‌گیرد.

## متغیرها
platformbotsd: `DATABASE_URL`، `NATS_URL`، `NATS_NKEY_SEED(_FILE)`، `SERVICE_SIGNING_KEY + SERVICE_PUBLIC_KEYS (per-service Ed25519 identity, LAW-SECCLOSE-01; the old shared secret is removed)`،
`PLATFORM_PUBLIC_KEY` (در compose از `PRODUCT_PLATFORM_KEY`)، `PLATFORM_ADMINS`، `ADMIN_ADDR`، `HEALTH_ADDR`؛ مهاجرت
`PRODUCT_MIGRATE_DSN`. paneld: `PLATFORMBOTS_ADMIN_URL`.

## آزمون
`PLATFORMBOTS_TEST_OWNER_DSN=postgres://…/postgres go test ./...`

## Forced join
Needs memberbotd running: a pool member-bot must be admin of each channel. The
operator adds a channel on the bot's "Forced join" page (channel number, button
title, invite link) and turns the `force_join` switch on.

## Broadcast

The bot that owns the token sends; this service keeps the queue, the counts
and who is blocked (migration 0003, expand-only). A bot asks on
`svc.v1.pbot.<bot>.broadcast.claim` and reports on `….settle`
(`products/kit/pbotcast`). A message must have reached the operator as a test
(«پیش‌نمایش برای من», so the operator has started the bot) before it can be
sent. The `broadcast` switch is on by default.

Install order: migration 0003 → NATS roles → platformbotsd → the three bots.
An old bot beside a new service sends nothing (the message waits in the
queue); a new bot beside an old service asks, gets no answer, says so once and
otherwise works as before.

## دکمه‌های ربات‌های پلتفرم

صفحهٔ «دکمه‌ها» در بخش هر ربات (ولت، کریتور، تبلیغ): جابه‌جایی، نام، رنگ، برداشتن و دکمهٔ خودتان؛ متن پیام‌ها بخشی از آن نیست. ویرایشگر همان `products/kit/bottext` و `products/webkit` است.

- هر ربات صفحه‌ها و دکمه‌هایش را خودش اعلام می‌کند (`Buttons()` در `internal/botui`) و همراه درخواست پیکربندی می‌فرستد؛ آزمون همان پکیج اگر دکمه‌ای اعلام‌نشده یا ساخته‌نشده باشد می‌شکند.
- چیدمان همراه جواب پیکربندی برمی‌گردد (هر ۳۰ ثانیه) و ربات آن را فقط در مسیر ارسال کیبورد اعمال می‌کند (`products/kit/botbuttons`).
- پرداخت، تأیید، انصراف، بررسی عضویت و بازگشت قفل‌اند: جابه‌جا و تغییر نام می‌شوند، برداشته نمی‌شوند. کلید `own_buttons` دکمه‌های افزوده را خاموش می‌کند.
- اعمال نمی‌شود: اعلان‌هایی که سرویس‌ها (creatord، adsd) خودشان می‌فرستند و کیبورد زیر کادر پیام.

ترتیب نصب: `platformbotsd migrate` (مهاجرت 0004) → `platformbotsd` → `paneld` → ربات‌ها. موضوع یا نقش تازهٔ NATS لازم نیست. ربات قدیمی با سرویس تازه و برعکس مثل قبل کار می‌کند.

## توکن ربات‌های خود پلتفرم

صفحهٔ «توکن ربات‌ها» در پنل (`/#/admin/bot-tokens`، فقط `PLATFORM_ADMINS`) برای کیف پول،
سازنده، تبلیغات، دستیار Nil و مانیتورینگ. توکنِ ذخیره‌شده با `kit/secretbox` رمز می‌شود و فقط
رمزشده روی NATS می‌رود. هیچ ذخیره‌ای نباشد یا سرویس جواب ندهد، توکن `.env` به کار می‌رود.
سرویس‌ها هر ۵ ثانیه می‌پرسند و بدون ری‌استارت عوض می‌شوند؛ هر توکن یک poller دارد.

### نصب
ترتیب: NATS ← `platformbotsd` ← `paneld` ← ربات‌ها و سرویس‌ها. در `/opt/creatorbot`:

1. کلید را یک بار بسازید و در `.env` بگذارید (اگر گم شود توکن‌های ذخیره‌شده باز نمی‌شوند):
   `echo "PLATFORMBOT_TOKEN_KEY=$(openssl rand -hex 32)" >> .env`
2. `docker-compose.yml`، `compose.platformbots.yml`، `compose.monitor.yml` و `compose.nilops.yml`
   تازه را بگذارید (متغیر `PLATFORMBOT_TOKEN_KEY`).
3. `natsauth` با `platform-nats` تازه دوباره اجرا شود و `cb-nats` پیکربندی را بازخوانی کند
   (فقط `kill -HUP` روی PID؛ هرگز `docker kill -s HUP`).
4. مهاجرت 0005: همان دستور `platformbotsd migrate` بالا با ایمیج تازه.
5. `docker compose up -d platformbotsd`، بعد `paneld`، بعد `walletbot creatorbot creatord adsbot adsd`
   و `nilagentd` و `monitord`.

ربات قدیمی کنار سرویس تازه و ربات تازه کنار سرویس قدیمی مثل امروز کار می‌کند (توکن `.env`).

### عوض کردن توکن
توکن تازه را «بررسی» و سپس «ذخیره» کنید. برای **ربات دیگر** `@username` آن را باید تایپ کنید؛
پیش از آن برای ربات سازنده در BotFather فرمان `/setdomain` را بزنید. پیوندها و دکمه‌هایی که از
`*_BOT_USERNAME` ساخته می‌شوند خودشان حدود ۱۰ ثانیه بعد نام تازه را می‌گیرند (`.env` فقط پشتیبان
است؛ نام خالی در `.env` یعنی همچنان بدون پیوند). سرویسی که توکنی را نمی‌خواند فقط نام‌ها را از
`svc.v1.pbot.names` می‌گیرد. پیوندهای قبلاً فرستاده‌شده روی ربات قدیمی می‌مانند.
توکنی که تلگرام دیگر نپذیرد تا حدود یک دقیقه در صفحه نشان داده می‌شود.
اگر توکنی لو رفته، در `.env` هم عوضش کنید.

### راه برگشت
- توکن قبلی: دکمهٔ «برگشت به توکن قبلی» در همان صفحه.
- اگر پنل باز نمی‌شود: ردیف ذخیره‌شده را خالی کنید تا همه به توکن `.env` برگردند
  (نام ربات: `wallet`، `creator`، `ads`، `nil`، `monitor`):
  `docker exec -i cb-postgres psql -U postgres -d platformbots -c "update bot_tokens set sealed = null, revision = revision + 1 where bot = 'creator'"`
- برگشت کل این قابلیت: ایمیج‌های قبلی را بالا بیاورید؛ مهاجرت 0005 فقط جدول اضافه کرده و می‌ماند.

### محدودیت‌ها
- سرویسی که وقتی `platformbotsd` خاموش است ری‌استارت شود با توکن `.env` بالا می‌آید (حتی اگر آن
  ربات دیگری باشد) و بعد از برگشتن سرویس خودش به توکن ذخیره‌شده می‌رود. پس توکن‌های `.env` را
  درست نگه دارید.
- «برگشت به تنظیمات سرور» برای رباتی که در `.env` توکنی ندارد رد می‌شود (`no_env_token`).
- nilagentd توکن ذخیره‌شده را فقط با `OPS_NATS_URL` می‌گیرد (`compose.nilops.yml`)؛ بدون آن صفحه
  این سرویس را «پاسخ نمی‌دهد» نشان می‌دهد.
- `WATCHDOG_BOT_TOKEN` از این صفحه عوض نمی‌شود.
