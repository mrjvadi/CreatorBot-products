-- اسکیمای Postgres محصول قرعه‌کشی (مرجع استقرار؛ اجرای محلی با store حافظه‌ای است).
-- همه جدول‌ها instance_id دارند، ایندکس یکتا با آن شروع می‌شود و RLS جداسازی
-- مشتری را در سطح دیتابیس هم اعمال می‌کند (الگوی promo / kit/pgstore).
-- هیچ جدول پولی نیست: جایزه را برگزارکننده می‌دهد و اشتراک ربات در kit/payments است.

CREATE TABLE giveaway_campaigns (
    instance_id        text NOT NULL,
    id                 text NOT NULL,
    title              text NOT NULL,
    description        text NOT NULL DEFAULT '',
    prize_text         text NOT NULL,
    winners_count      int  NOT NULL CHECK (winners_count >= 1),
    status             text NOT NULL CHECK (status IN ('draft','active','drawn','settled','cancelled')),
    starts_at          timestamptz NOT NULL,
    ends_at            timestamptz NOT NULL,
    timezone           text NOT NULL DEFAULT 'Asia/Tehran',
    channels           jsonb NOT NULL DEFAULT '[]',
    base_tickets       int NOT NULL CHECK (base_tickets >= 1),
    invite_points      int NOT NULL DEFAULT 0,
    invite_cap_per_user int NOT NULL DEFAULT 0,
    seed_commitment    text,
    seed_sealed        bytea,           -- رمز‌شده با kit/secretbox؛ فقط موقع قرعه باز می‌شود
    snapshot_hash      text,
    extended_once      boolean NOT NULL DEFAULT false,
    created_by         bigint NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    published_at       timestamptz,
    PRIMARY KEY (instance_id, id)
);

CREATE TABLE giveaway_participants (
    instance_id  text NOT NULL,
    campaign_id  text NOT NULL,
    telegram_id  bigint NOT NULL,
    display_name text NOT NULL DEFAULT '',
    invited_by   bigint,
    invite_code  text NOT NULL,
    joined_at    timestamptz NOT NULL DEFAULT now(),
    status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','disqualified')),
    risk_score   int NOT NULL DEFAULT 0,
    PRIMARY KEY (instance_id, campaign_id, telegram_id),
    UNIQUE (instance_id, campaign_id, invite_code),
    CHECK (invited_by IS NULL OR invited_by <> telegram_id)  -- دعوت خودی در سطح دیتابیس هم ممنوع
);

CREATE TABLE giveaway_point_events (
    instance_id text NOT NULL,
    id          text NOT NULL,
    campaign_id text NOT NULL,
    telegram_id bigint NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('base','invite','revoke','manual_adjust')),
    points      int NOT NULL,
    ref_id      bigint,
    status      text NOT NULL CHECK (status IN ('pending','confirmed','revoked')),
    confirm_at  timestamptz,
    revoke_until timestamptz,
    reason      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (instance_id, id)
);
CREATE INDEX giveaway_points_lookup ON giveaway_point_events (instance_id, campaign_id, telegram_id);

CREATE TABLE giveaway_draws (
    instance_id   text NOT NULL,
    campaign_id   text NOT NULL,
    snapshot      jsonb NOT NULL,
    snapshot_hash text NOT NULL,
    commitment    text NOT NULL,
    seed_revealed text NOT NULL,
    winners       jsonb NOT NULL,
    alternates    jsonb NOT NULL,
    drawn_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (instance_id, campaign_id)
);

CREATE TABLE giveaway_prize_claims (
    instance_id text NOT NULL,
    campaign_id text NOT NULL,
    telegram_id bigint NOT NULL,
    rank        int NOT NULL,
    status      text NOT NULL CHECK (status IN ('pending','claimed','delivered','expired','replaced')),
    deadline    timestamptz NOT NULL,
    claimed_at  timestamptz,
    delivered_at timestamptz,
    PRIMARY KEY (instance_id, campaign_id, rank, telegram_id)
);

CREATE TABLE giveaway_fraud_flags (
    instance_id text NOT NULL,
    id          text NOT NULL,
    campaign_id text NOT NULL,
    telegram_id bigint NOT NULL,
    rule        text NOT NULL,
    detail      text NOT NULL DEFAULT '',
    severity    text NOT NULL DEFAULT 'medium',
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','dismissed','actioned')),
    reviewed_by bigint,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (instance_id, id)
);

CREATE TABLE giveaway_audit_log (
    instance_id text NOT NULL,
    actor_id    bigint NOT NULL,
    action      text NOT NULL,
    target      text NOT NULL DEFAULT '',
    reason      text NOT NULL DEFAULT '',
    at          timestamptz NOT NULL DEFAULT now()
);

-- RLS: نقش اپ فقط ردیف‌های instance جاری (current_setting) را می‌بیند.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['giveaway_campaigns','giveaway_participants','giveaway_point_events',
                           'giveaway_draws','giveaway_prize_claims','giveaway_fraud_flags','giveaway_audit_log']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($f$CREATE POLICY tenant_isolation ON %I
                      USING (instance_id = current_setting('app.instance_id', true))
                      WITH CHECK (instance_id = current_setting('app.instance_id', true))$f$, t);
  END LOOP;
END $$;
