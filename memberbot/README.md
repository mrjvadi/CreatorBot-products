# memberbot

رباتِ تلگرامیِ خودِ پلتفرم برای یک کار: جواب‌دادن به «کاربرِ X عضوِ چتِ Y هست؟»
(`svc.v1.member.check`، قرارداد: `platform-contracts/member/v1`). uploader برای قفلِ
کانال‌های اسپانسر و ads برای بررسیِ ماندنِ اعضا از آن می‌پرسند؛ هیچ محصولی توکنِ
ربات را نمی‌بیند. دیتابیس ندارد؛ تنها حافظه‌اش یک cacheِ موقت در RAM است. طراحی و
دلیل‌ها: [`DESIGN.md`](DESIGN.md).

## آگهی‌دهنده چطور ربات را اضافه کند

تلگرام فهرستِ اعضای کانال را فقط به **ادمین** می‌دهد. پس آگهی‌دهنده باید رباتِ
پلتفرم را در کانالش **ادمین** کند. هیچ دسترسیِ دیگری لازم نیست.
`can_invite_users` در فاز ۱ لازم نیست، ولی برای فاز ۲ (لینکِ دعوتِ اختصاصی)
پیشنهاد می‌شود از همین حالا داده شود. ربات که ادمین نباشد (یا عزل شود) جوابِ آن چت
`unverifiable` است، نه «عضو نیست».

## جواب‌ها

| وضعیت | `member` | `status` | `unverifiable` |
|---|---|---|---|
| عضو، ادمین، سازنده | `true` | همان | — |
| رفته / اخراج‌شده | `false` | `left` / `kicked` | — |
| `restricted` و هنوز عضو | `true` | `restricted` | — |
| `restricted` با `is_member=false` | `false` | `left` | — |
| تلگرام کاربر را نمی‌شناسد | `false` | `left` | — |
| ربات در آن چت ادمین نیست، 429، شبکه، 5xx، مهلت | `false` | `unknown` | `true` |

`unverifiable` یعنی «نتوانستم بپرسم»، هرگز حدس نیست. درخواستِ نامعتبر
`invalid_argument` و عبور از سهمیهٔ هر فراخوان `resource_exhausted` می‌گیرد.

## اجرا

```sh
docker build -f memberbot/Dockerfile -t registry/memberbotd:<version> .   # از ریشهٔ مخزن
docker run --read-only --cap-drop ALL -e BOT_TOKEN=... -e NATS_URL=... registry/memberbotd:<version>
```

بدونِ `BOT_TOKEN` بالا می‌آید، در لاگ خطا می‌دهد و همه را `unverifiable` جواب می‌دهد؛
`/readyz` در این حالت ۵۰۳ است. توکنی که `getMe` با 401 رد کند باعثِ خروج با کدِ غیرصفر
می‌شود (با ری‌استارت درست نمی‌شود)؛ خطای دیگرِ `getMe` با backoff تکرار می‌شود.
`GET /healthz` (زنده) و `GET /readyz` (NATS وصل و توکن تنظیم‌شده) روی `HEALTH_ADDR`؛
imageِ distroless شل ندارد.

**فقط یک replica باید getUpdates کند** (تلگرام برای یک توکن یک poller می‌پذیرد).
روی بقیه `POLL_UPDATES=false`؛ جواب‌دادن به check روی همه کار می‌کند.

## استخرِ ربات‌ها

با چند توکن، هر ربات poller و checkerِ خودش را دارد و همه در یک پراسس‌اند
(`POOL-SPEC.md` §۱). `member.check` به رباتی می‌رود که در آن چت ادمین است (کم‌بارترین)؛
اگر هیچ‌کدام ادمین نیست `unverifiable` است. سه پرسشِ تازه و یک رویداد (قرارداد
`member/v1`):

| subject | نوع | چیست |
|---|---|---|
| `svc.v1.member.standing` | پرسش | `{caller, chat_id}` ← `{covered, bots:[{username, admin, can_invite}]}`؛ `covered` یعنی دست‌کم یک ربات سالم ادمین با حقِ دعوت است |
| `svc.v1.member.suggest` | پرسش | `{caller, n≤5}` ← `{bots:[{username, chats, checks_per_hour, add_url}]}`؛ کم‌بارترین اول (امتیاز = `chats×10 + checks_per_hour`)، فقط رباتِ سالم |
| `svc.v1.member.admin.pool` | پرسشِ اپراتور | `{caller}` ← `{bots:[{username, chats, checks_per_hour, healthy}]}`؛ هیچ توکنی بیرون نمی‌رود |
| `evt.v1.member.standing.changed` | رویداد | `{chat_id, covered, at}` وقتی پوششِ یک چت عوض شد (ربات ادمین شد/ادمینی را از دست داد) |

توکنِ ردشده توسطِ تلگرام فقط همان ربات را ناسالم می‌کند (در `admin.pool` دیده می‌شود)؛
بقیه کار می‌کنند. پراسس فقط وقتی تمام می‌شود که **همهٔ** توکن‌ها رد شده باشند. بعد از
ری‌استارت، چتی که هیچ رباتی دربارهٔ‌اش نمی‌داند با `getChatMember` از خودِ ربات پرسیده
می‌شود (تلگرام `my_chat_member` را دوباره نمی‌فرستد). سهمیهٔ `caller` به‌ازای هر ربات
حساب می‌شود، پس سقفِ مؤثر تا N برابر است.

## متغیرهای env

| متغیر | پیش‌فرض | چیست |
|---|---|---|
| `MEMBERBOT_TOKENS` | خالی | توکنِ چند رباتِ استخر، با کاما (`<id>:<secret>,…`)؛ هرگز لاگ نمی‌شود |
| `MEMBERBOT_TOKENS_FILE` | خالی | مسیرِ فایلِ توکن‌ها (با کاما یا هر خط یکی، مثل secretِ mount‌شده)؛ با `MEMBERBOT_TOKENS` ترکیب می‌شود و تکراری‌ها حذف می‌شوند |
| `BOT_TOKEN` | خالی | توکنِ یک ربات؛ فقط وقتی دو متغیرِ بالا خالی‌اند (استخرِ یک‌تایی). هرگز لاگ نمی‌شود. هیچ‌کدام = همه `unverifiable` |
| `NATS_URL` | `nats://127.0.0.1:4222` | |
| `NATS_NKEY_SEED` | خالی | seedِ NKeyِ نقشِ این سرویس (`SU…`)؛ **secret**، هرگز لاگ یا commit نشود. seedِ بدشکل = سرویس بالا نمی‌آید |
| `NATS_NKEY_SEED_FILE` | خالی | به‌جای seed: مسیرِ فایلِ seed (فقط یکی از این دو) |
| `NATS_INBOX_PREFIX` | خالی | پیشوندِ پاسخ‌ها، مثلاً `_INBOX.<نقش>`؛ natsauth همراهِ seed می‌نویسد |
| `TELEGRAM_API_BASE` | خالی | سرورِ دیگرِ Bot API (محلی یا fake)؛ باید `http(s)://host` باشد |
| `POLL_UPDATES` | `true` | `false` روی replicaهای اضافه |
| `CACHE_MEMBER_TTL` | `10m` | عمرِ جوابِ «عضو» |
| `CACHE_NONMEMBER_TTL` | `1m` | عمرِ جوابِ «عضو نیست» |
| `CACHE_MAX` | `100000` | سقفِ ورودی‌های cache؛ قدیمی‌ترین‌ها بیرون می‌روند |
| `TG_RATE`، `TG_BURST` | `20`، `40` | سهمیهٔ کلِ تماس با تلگرام (در ثانیه، burst) |
| `CALLER_RATE`، `CALLER_BURST` | `5`، `20` | سهمیهٔ هر `caller` |
| `CALLER_RATES` | خالی | استثناها، `name:rate,…` (مثلاً `ads:50`)؛ burst هم به همان نسبت بزرگ می‌شود. جداکننده آخرین `:` است |
| `PLATFORM_PUBLIC_KEY` | خالی | کلیدِ عمومیِ پنل (۶۴ رقمِ hex، همان که محصول‌ها دارند)؛ برای ربات‌های کمکی |
| `MEMBERBOT_SERVICE_KEY` | خالی | کلیدِ سرویسِ `memberbot` برای پرسیدنِ مالکِ instance از creator؛ **secret**. با قبلی یا هر دو، یا هیچ‌کدام |
| `HEALTH_ADDR` | `:8091` | `/healthz`، `/readyz` |
| `INSTANCE_ID` | تصادفی | هویتِ این پراسس در health |
| `LOG_LEVEL` | `info` | `debug` هر check را (caller، chat، member، unverifiable، cached) لاگ می‌کند |

هر درخواستِ ردشده با caller و chat در سطحِ Warn لاگ می‌شود. نامِ کاربر و توکن هرگز.

## تست

```sh
go vet ./... && go test -race -count=1 ./...
```

تستِ `cmd/memberbotd` با `nats-server` واقعی (اگر در PATH باشد؛ وگرنه skip) کلِ سیم‌کشی
را در برابر یک Bot APIِ ساختگی (`httptest`) اجرا می‌کند و پاکت‌های request/reply را با
همان شکلِ کلاینتِ uploader بررسی می‌کند. در `devstack` همین سرویس با `faketg` بالا
می‌آید و `scripts/e2e.sh` مرحلهٔ ۸ آن را می‌آزماید.

## وضعیت

| قطعه | وضعیت |
|---|---|
| `internal/checker` — اعتبارسنجی، سهمیه، cache، singleflight، جدولِ خطاها | ✅ تست‌شده (`-race`) |
| `internal/updates` — long-poll، offset، backoff، 429 | ✅ تست‌شده |
| `cmd/memberbotd` — config، getMe، serve، health | ✅ تست‌شده روی nats-server واقعی |
| `platform-sdk-go/tg` — `GetUpdatesFor`، `ChatMemberUpdated` | ✅ تست‌شده |
| اجرا در devstack با faketg | ✅ `scripts/e2e.sh` مرحلهٔ ۸ |
| اجرا با تلگرامِ واقعی و ادمین‌شدن در یک کانال | ⬜ هنوز اجرا نشده |
| احرازِ هویتِ NATS (G-31) | ⬜ بیرون از این سرویس؛ امروز هر کسی روی bus می‌تواند بپرسد (DESIGN §۶) |

## فاز ۲ — اینجا نیست

لینکِ دعوتِ اختصاصیِ هر instance (`createChatInviteLink`) برای attribution، رویدادِ
ورود/خروج با `invite_link` و تأییدِ ادمین‌بودنِ memberbot هنگامِ ثبتِ کمپین. نیاز به
قراردادِ تازه و تغییرِ ads دارد؛ [DESIGN §۱](DESIGN.md). آنچه عمداً نیست (پایگاهِ
داده، HTTP API، چند ربات): [DESIGN §۸](DESIGN.md).

## استقرار: صف ماندگار و NATS

ترتیب: کانفیگ NATS، ads، memberbot، creator، panel.

- **نقش NATS را دوباره بسازید** (`natsauth`): memberbot حالا برای تأیید رویدادها inbox می‌خواهد (`NATS_INBOX_PREFIX=_INBOX.memberbot`). بدون آن هیچ رویدادی تأیید نمی‌شود و صف پر می‌شود.
- `PUBLISHER_STATE_DIR` باید پوشهٔ ماندگار و قابل‌نوشتن برای uid 65532 باشد (`outbox.jsonl` و وضعیت ناشر آنجاست).
- `ADMIN_IDS` را برای adsd تنظیم کنید تا خارج شدن ربات از کانال به اپراتور خبر داده شود.

## افزودن ربات ممبر از پنل (اختیاری)

بدون `DATABASE_URL` و `MEMBERBOT_TOKEN_KEY` استخر همان توکن‌های env است و چیزی عوض نمی‌شود.
با هر دو، مالک پلتفرم از پنل ربات اضافه و برداشته می‌کند (`panel/SPEC-PLATFORM-BOTS.md` گام ۵).
راه‌اندازی، یک بار (در `/opt/creatorbot`، تصویر تازهٔ memberbotd):

```sh
set -a; . ./.env; set +a   # MEMBERBOT_DB_PASSWORD (فقط حرف و رقم)، MEMBERBOT_TOKEN_KEY (openssl rand -hex 32)
docker exec -i cb-postgres psql -U postgres -c 'create database memberbot'
export PRODUCT_MIGRATE_DSN="postgres://postgres:$PG_PASSWORD@postgres:5432/memberbot?sslmode=disable"
docker compose run --rm -e PRODUCT_MIGRATE_DSN memberbotd migrate
{
  printf "\\set password '%s'\n" "$MEMBERBOT_DB_PASSWORD"
  echo "create role memberbot_svc login password :'password' in role memberbot_app;"
  echo "revoke connect on database memberbot from public;"
  echo "grant connect on database memberbot to memberbot_svc;"
} | docker exec -i cb-postgres psql -U postgres -v ON_ERROR_STOP=1 -d memberbot
unset PRODUCT_MIGRATE_DSN
```

سپس در `.env`:
`MEMBERBOT_DATABASE_URL=postgres://memberbot_svc:<رمز>@postgres:5432/memberbot?sslmode=disable` و `MEMBERBOT_TOKEN_KEY`،
در compose سرور دو متغیر `DATABASE_URL` و `MEMBERBOT_TOKEN_KEY` برای `memberbotd` (مثل
`devstack/deploy-prod/docker-compose.yml`)، و `docker compose up -d memberbotd`.
`MEMBERBOT_TOKEN_KEY` را نگه دارید: بدون آن توکن‌های ذخیره‌شده باز نمی‌شوند.
پیش از هر ارتقا `memberbotd migrate` دوباره اجرا شود. ربات باید webhook نداشته باشد و جای دیگری polling نشود.

## ربات‌های کمکی (ارسال بنر)

قواعد امنیتی در [SPEC-POSTER.md](SPEC-POSTER.md). بدون سه چیز زیر این بخش خاموش و نامرئی است و
ربات‌های ممبر مثل قبل کار می‌کنند: `DATABASE_URL`، `POLL_UPDATES=true` و دست‌کم یک ربات سالم با نقش
«ارسال‌کننده» (از پنل). برای ارسال، دو متغیر `PLATFORM_PUBLIC_KEY` و `MEMBERBOT_SERVICE_KEY` هم لازم است.

### نصب، به همین ترتیب

۱. **نقش‌های NATS.** با همان فرمان قبلی `natsauth gen` (seedها حفظ می‌شوند) و سپس `kill -HUP <PID>`
   روی nats-server. هرگز `docker kill -s HUP` نزنید (بعد از ریبوت کانتینر بالا نمی‌آید).
۲. **memberbot.** کلید سرویس را بدون گذاشتن راز در خط فرمان بسازید:

```sh
set -a; . ./.env; set +a
printf 'MEMBERBOT_SERVICE_KEY=%s\n' "$(python3 -c 'import hmac,hashlib,os;print(hmac.new(os.environ["SERVICE_SIGNING_KEY + SERVICE_PUBLIC_KEYS (per-service Ed25519 identity, LAW-SECCLOSE-01; the old shared secret is removed)"].encode(),b"memberbot",hashlib.sha256).hexdigest())')" >> .env
```

   `PLATFORM_PUBLIC_KEY` و `MEMBERBOT_SERVICE_KEY` را به `environment` سرویس `memberbotd` در compose
   اضافه کنید، تصویر تازه را بسازید، `memberbotd migrate` (مهاجرت `0002_poster.sql`) و سپس
   `docker compose up -d memberbotd`.
۳. **panel**، سپس در صفحهٔ «ربات‌های ممبر» به یک ربات نقش ارسال بدهید.
۴. **promo** (محصول). مهاجرت‌های خودش را دارد؛ [README آن](../products/promo/README.md).

فقط **یک** نمونه از memberbot با `POLL_UPDATES=true` فایل‌ها و پیام‌ها را جواب دهد؛ تکه‌های فایل در حافظهٔ
همان پراسس جمع می‌شوند.

### راه برگشت

- خاموش کردن بدون نصب دوباره: کلید «ربات کمکی» در پنل، یا برداشتن نقش ارسال از ربات‌ها.
- برگشت کامل: دو متغیر را بردارید، یا تصویر قبلی memberbotd را بالا بیاورید. مهاجرت ۰۰۰۲ فقط جدول
  اضافه می‌کند و نسخهٔ قبلی آن‌ها را نادیده می‌گیرد؛ جدولی را پاک نکنید.
