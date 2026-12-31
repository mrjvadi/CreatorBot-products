# پی‌وی من (PVME)

رله چت خصوصی دوطرفه با کنسول مالک در مینی‌اپ. Sellable=false و PriceSet=false تا بسته‌شدن P0ها (Postgres و RLS، سفر واقعی تلگرام، قیمت مالک).

- بیلد تولیدی fail-closed است: `PVME_INSTANCE_ID` و `PVME_OWNER_ID` و `PVME_BOT_TOKEN` لازم‌اند؛ route شبیه‌سازی و MakeInitData در آن نیست.
- دموی داده جعلی فقط با تگ demo و env صریح روی loopback و بدون توکن واقعی: `PVME_DEMO=1 go run -tags demo .`
- سیم‌کشی مشترک: `products/platformwiring` (هویت هر نمونه، entitlement fail-closed، کاتالوگ).
