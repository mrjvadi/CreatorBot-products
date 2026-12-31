-- shop-support production schema (Postgres).
-- Every table carries instance_id as the leading key column; RLS forces
-- per-instance isolation (kit/pgstore pattern). Money columns are amount
-- + currency + kit/payments reference only: balances live in botpay
-- (subscription) and order money goes directly to the seller through
-- kit/payments. There is no escrow table and no commission column.

CREATE TABLE categories (
  instance_id text NOT NULL,
  id          text NOT NULL,
  title_fa    text NOT NULL DEFAULT '',
  title_en    text NOT NULL DEFAULT '',
  PRIMARY KEY (instance_id, id)
);

CREATE TABLE products (
  instance_id       text NOT NULL,
  id                text NOT NULL,
  category_id       text,
  title_fa          text NOT NULL DEFAULT '',
  title_en          text NOT NULL DEFAULT '',
  desc_fa           text NOT NULL DEFAULT '',
  desc_en           text NOT NULL DEFAULT '',
  price             bigint NOT NULL CHECK (price >= 0),
  currency          text NOT NULL,
  stock             int NOT NULL DEFAULT -1, -- -1 = unlimited
  delivery          text NOT NULL CHECK (delivery IN ('digital','manual')),
  status            text NOT NULL CHECK (status IN ('draft','published','archived')),
  source            text NOT NULL DEFAULT 'manual',
  source_channel_id bigint,
  source_post_id    bigint,
  created_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, id),
  UNIQUE (instance_id, source_channel_id, source_post_id)
);

CREATE TABLE stock_items (
  instance_id text NOT NULL,
  id          text NOT NULL,
  product_id  text NOT NULL,
  payload_enc bytea NOT NULL, -- kit/secretbox; revealed only after payment
  order_id    text,
  PRIMARY KEY (instance_id, id)
);
CREATE INDEX stock_items_available ON stock_items (instance_id, product_id) WHERE order_id IS NULL;

CREATE TABLE carts (
  instance_id text NOT NULL,
  buyer_id    bigint NOT NULL,
  items       jsonb NOT NULL DEFAULT '[]',
  PRIMARY KEY (instance_id, buyer_id)
);

CREATE TABLE orders (
  instance_id     text NOT NULL,
  id              text NOT NULL,
  buyer_id        bigint NOT NULL,
  items           jsonb NOT NULL, -- snapshot of title/price at purchase
  total           bigint NOT NULL,
  currency        text NOT NULL,
  status          text NOT NULL CHECK (status IN
                    ('pending_payment','paid','delivering','delivered','cancelled')),
  pay_ref         text,           -- kit/payments reference
  idempotency_key text NOT NULL,
  tracking_code   text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  paid_at         timestamptz,
  PRIMARY KEY (instance_id, id),
  UNIQUE (instance_id, buyer_id, idempotency_key)
);

CREATE TABLE buyers ( -- CRM record per shop customer
  instance_id       text NOT NULL,
  telegram_id       bigint NOT NULL,
  lang              text NOT NULL DEFAULT 'fa',
  first_seen        timestamptz NOT NULL DEFAULT now(),
  last_seen         timestamptz NOT NULL DEFAULT now(),
  orders_count      int NOT NULL DEFAULT 0,
  total_spent       bigint NOT NULL DEFAULT 0,
  tags              text[] NOT NULL DEFAULT '{}',
  broadcast_opt_in  boolean NOT NULL DEFAULT false,
  first_purchase_at timestamptz,
  PRIMARY KEY (instance_id, telegram_id)
);

CREATE TABLE tickets (
  instance_id text NOT NULL,
  id          text NOT NULL,
  buyer_id    bigint NOT NULL,
  subject     text NOT NULL,
  order_id    text,
  status      text NOT NULL CHECK (status IN ('open','answered','closed')),
  priority    text NOT NULL DEFAULT 'normal',
  csat        int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, id)
);

CREATE TABLE ticket_messages (
  instance_id text NOT NULL,
  ticket_id   text NOT NULL,
  seq         int NOT NULL,
  sender      text NOT NULL CHECK (sender IN ('buyer','owner')),
  body        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, ticket_id, seq)
);

CREATE TABLE channel_links (
  instance_id     text NOT NULL,
  channel_id      bigint NOT NULL,
  bot_is_admin    boolean NOT NULL,
  owner_confirmed boolean NOT NULL,
  linked_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, channel_id),
  CHECK (bot_is_admin AND owner_confirmed)
);

CREATE TABLE import_drafts (
  instance_id text NOT NULL,
  id          text NOT NULL,
  channel_id  bigint NOT NULL,
  post_id     bigint NOT NULL,
  title       text NOT NULL,
  descr       text NOT NULL DEFAULT '',
  price       bigint, -- NULL = not stated in the post; never invented
  currency    text NOT NULL,
  missing     text[] NOT NULL DEFAULT '{}',
  status      text NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','approved','rejected')),
  product_id  text,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, id),
  UNIQUE (instance_id, channel_id, post_id)
);

CREATE TABLE shop_settings (
  instance_id text PRIMARY KEY,
  settings    jsonb NOT NULL
);

-- RLS: forced on every table, bound to the instance the app sets per
-- connection with set_config('app.instance_id', ..., false). A connection
-- that never identifies itself sees zero rows (NULL matches nothing).
-- The app role must not be superuser/BYPASSRLS (LAW-TENANT-01).
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['categories','products','stock_items','carts',
    'orders','buyers','tickets','ticket_messages','channel_links',
    'import_drafts','shop_settings']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I '
      'USING (instance_id = current_setting(''app.instance_id'', true)) '
      'WITH CHECK (instance_id = current_setting(''app.instance_id'', true))', t);
  END LOOP;
END $$;
