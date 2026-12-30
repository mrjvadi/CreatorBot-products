-- 0001_vpn.sql — the VPN bot's schema. Every file is wrapped in a transaction
-- by the runner (no begin/commit here) and is expand-only.
--
-- Tenant isolation is enforced by Postgres: every table has instance_id, a
-- policy on vpn_current_instance() and FORCE ROW LEVEL SECURITY. The app role
-- (vpn_app, no BYPASSRLS, not the owner) identifies itself with
--   select set_config('vpn.instance', '<PRODUCT_INSTANCE_ID>', false)
-- once per connection; a connection that did not sees no rows.
-- Money is an integer in the currency's minor unit, never a float.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'vpn_app') then
        create role vpn_app nologin;
    end if;
end $$;

create or replace function vpn_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('vpn.instance', true), '')
$$;

-- ── admins ────────────────────────────────────────────────────────────────
create table admins (
    instance_id  text   not null default vpn_current_instance(),
    telegram_id  bigint not null,
    is_owner     boolean not null default false,
    can_panels   boolean not null default false,
    can_catalog  boolean not null default false,
    can_users    boolean not null default false,
    can_payments boolean not null default false,
    can_settings boolean not null default false,
    can_admins   boolean not null default false,
    can_stats    boolean not null default true,
    added_by     bigint,
    created_at   timestamptz not null default now(),
    primary key (instance_id, telegram_id)
);

-- ── panels ────────────────────────────────────────────────────────────────
-- config_sealed is secretbox(JSON of address and credentials); it is written
-- but never read back by the API. host is the plain, non-secret part to show.
-- health_error is a failure CLASS (never a message from the panel).
create table panels (
    instance_id       text   not null default vpn_current_instance(),
    id                integer generated always as identity,
    name              text   not null check (char_length(name) between 1 and 64),
    kind              text   not null check (kind in ('marzban','marzneshin','xui','hiddify','pasarguard','manual')),
    host              text   not null default '' check (char_length(host) <= 255),
    config_sealed     bytea,
    inbounds          text[] not null default '{}',
    sub_base_url      text   not null default '' check (char_length(sub_base_url) <= 255),
    insecure_tls      boolean not null default false,
    enabled           boolean not null default true,
    health            text   not null default 'unknown' check (health in ('unknown','healthy','unhealthy')),
    health_checked_at timestamptz,
    health_error      text   not null default '' check (health_error in ('','auth','unavailable','rejected','out_of_stock','config','other')),
    fail_streak       integer not null default 0 check (fail_streak >= 0),
    next_check_at     timestamptz,
    created_at        timestamptz not null default now(),
    updated_at        timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, name),
    check ((kind = 'manual') = (config_sealed is null))
);

-- ── catalog ───────────────────────────────────────────────────────────────
create table locations (
    instance_id text   not null default vpn_current_instance(),
    id          integer generated always as identity,
    label       text   not null check (char_length(label) between 1 and 64),
    sort        integer not null default 0,
    visible     boolean not null default true,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, label)
);

create table location_panels (
    instance_id text    not null default vpn_current_instance(),
    location_id integer not null,
    panel_id    integer not null,
    primary key (instance_id, location_id, panel_id),
    foreign key (instance_id, location_id) references locations (instance_id, id) on delete cascade,
    foreign key (instance_id, panel_id) references panels (instance_id, id) on delete restrict
);

create table categories (
    instance_id text   not null default vpn_current_instance(),
    id          integer generated always as identity,
    title       text   not null check (char_length(title) between 1 and 64),
    sort        integer not null default 0,
    visible     boolean not null default true,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, title)
);

-- volume_gb null = unlimited. user_limit 0 = no cap on simultaneous devices.
create table products (
    instance_id text    not null default vpn_current_instance(),
    id          integer generated always as identity,
    category_id integer,
    title       text    not null check (char_length(title) between 1 and 96),
    volume_gb   integer check (volume_gb is null or volume_gb between 1 and 100000),
    days        integer not null check (days between 1 and 3650),
    price_minor bigint  not null check (price_minor >= 0),
    currency    text    not null check (currency ~ '^[A-Z]{3,5}$'),
    user_limit  integer not null default 0 check (user_limit between 0 and 1000),
    visible     boolean not null default true,
    sort        integer not null default 0,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, category_id) references categories (instance_id, id) on delete set null (category_id)
);

create table product_locations (
    instance_id text    not null default vpn_current_instance(),
    product_id  integer not null,
    location_id integer not null,
    primary key (instance_id, product_id, location_id),
    foreign key (instance_id, product_id) references products (instance_id, id) on delete cascade,
    foreign key (instance_id, location_id) references locations (instance_id, id) on delete cascade
);

-- ── customers ─────────────────────────────────────────────────────────────
create table users (
    instance_id text   not null default vpn_current_instance(),
    telegram_id bigint not null check (telegram_id > 0),
    joined_at   timestamptz not null default now(),
    blocked     boolean not null default false,
    phone       text   not null default '' check (phone = '' or phone ~ '^\+?[0-9]{6,15}$'),
    primary key (instance_id, telegram_id)
);

-- ── services: what a customer bought, with the product frozen at the sale ──
-- volume_bytes 0 = unlimited; expires_at null = never / not started.
-- remote_username is unique per panel for ever (a removed account's name is
-- never handed out again).
create table services (
    instance_id     text    not null default vpn_current_instance(),
    id              bigint  generated always as identity,
    user_id         bigint  not null,
    product_id      integer,
    product_title   text    not null check (char_length(product_title) <= 96),
    price_minor     bigint  not null check (price_minor >= 0),
    currency        text    not null check (currency ~ '^[A-Z]{3,5}$'),
    panel_id        integer not null,
    location_id     integer,
    remote_username text    not null check (remote_username ~ '^[a-z0-9_]{3,32}$'),
    status          text    not null default 'active' check (status in ('active','disabled','expired','limited','on_hold','removed')),
    volume_bytes    bigint  not null default 0 check (volume_bytes >= 0),
    used_bytes      bigint  not null default 0 check (used_bytes >= 0),
    expires_at      timestamptz,
    sub_url         text    not null default '' check (char_length(sub_url) <= 1024),
    synced_at       timestamptz,
    created_at      timestamptz not null default now(),
    removed_at      timestamptz,
    primary key (instance_id, id),
    unique (instance_id, panel_id, remote_username),
    foreign key (instance_id, user_id) references users (instance_id, telegram_id) on delete restrict,
    foreign key (instance_id, panel_id) references panels (instance_id, id) on delete restrict,
    foreign key (instance_id, product_id) references products (instance_id, id) on delete set null (product_id),
    foreign key (instance_id, location_id) references locations (instance_id, id) on delete set null (location_id),
    check ((status = 'removed') = (removed_at is not null))
);
create index services_by_user on services (instance_id, user_id);
create index services_by_expiry on services (instance_id, expires_at) where status <> 'removed';

-- ── orders and payments (skeleton: the flows come later) ──────────────────
-- idempotency_key: one request, at most one order, whatever is retried (V2).
create table orders (
    instance_id     text   not null default vpn_current_instance(),
    id              bigint generated always as identity,
    user_id         bigint not null,
    kind            text   not null check (kind in ('buy','renew','extra_volume','extra_days','move','topup')),
    idempotency_key text   not null check (char_length(idempotency_key) between 1 and 128),
    status          text   not null default 'pending' check (status in ('pending','paid','fulfilled','failed','refunded','cancelled')),
    amount_minor    bigint not null check (amount_minor >= 0),
    currency        text   not null check (currency ~ '^[A-Z]{3,5}$'),
    product_id      integer,
    service_id      bigint,
    detail          jsonb  not null default '{}',
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, idempotency_key),
    foreign key (instance_id, user_id) references users (instance_id, telegram_id) on delete restrict,
    foreign key (instance_id, product_id) references products (instance_id, id) on delete set null (product_id),
    foreign key (instance_id, service_id) references services (instance_id, id) on delete set null (service_id)
);
create index orders_by_user on orders (instance_id, user_id, created_at desc);

create table payments (
    instance_id   text   not null default vpn_current_instance(),
    id            bigint generated always as identity,
    order_id      bigint not null,
    method        text   not null check (method in ('wallet','card','stars','gateway')),
    status        text   not null default 'pending' check (status in ('pending','approved','rejected','refunded')),
    amount_minor  bigint not null check (amount_minor >= 0),
    currency      text   not null check (currency ~ '^[A-Z]{3,5}$'),
    reference     text   not null default '' check (char_length(reference) <= 128),
    decided_by    bigint,
    decided_at    timestamptz,
    created_at    timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, order_id) references orders (instance_id, id) on delete restrict
);

-- ── manual stock: ready configs the admin pasted ──────────────────────────
-- config_sealed is secretbox(config); config_hash (sha256 of the config) only
-- stops the same config being imported twice. A config is sold once: holder
-- is set by a locked claim; retiring it keeps the row but never hands it out.
create table stock_items (
    instance_id     text    not null default vpn_current_instance(),
    id              bigint  generated always as identity,
    panel_id        integer not null,
    config_sealed   bytea   not null,
    config_hash     text    not null check (config_hash ~ '^[0-9a-f]{64}$'),
    holder_username text    check (holder_username ~ '^[a-z0-9_]{3,32}$'),
    claimed_at      timestamptz,
    retired_at      timestamptz,
    created_at      timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, panel_id, config_hash),
    foreign key (instance_id, panel_id) references panels (instance_id, id) on delete restrict,
    check ((holder_username is null) = (claimed_at is null))
);
create unique index stock_one_holder on stock_items (instance_id, panel_id, holder_username)
    where holder_username is not null and retired_at is null;
create index stock_free on stock_items (instance_id, panel_id, id)
    where holder_username is null and retired_at is null;

-- ── settings: key -> value ────────────────────────────────────────────────
create table settings (
    instance_id text not null default vpn_current_instance(),
    key         text not null check (char_length(key) between 1 and 64),
    value       text not null check (char_length(value) <= 200),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, key)
);

-- ── audit log: append-only, every admin action that matters (V9) ──────────
create table audit_log (
    instance_id text   not null default vpn_current_instance(),
    id          bigint generated always as identity,
    at          timestamptz not null default now(),
    actor       bigint not null,
    action      text   not null check (char_length(action) between 1 and 64),
    target      text   not null default '' check (char_length(target) <= 128),
    detail      jsonb  not null default '{}',
    primary key (instance_id, id)
);
create index audit_by_time on audit_log (instance_id, at desc);

-- ── RLS ───────────────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['admins','panels','locations','location_panels','categories','products',
        'product_locations','users','services','orders','payments','stock_items','settings','audit_log'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on admins, panels, locations, location_panels, categories, products,
    product_locations, users, services, orders, payments, stock_items, settings to vpn_app;
-- the log only grows: the app can neither rewrite nor erase it
grant select, insert on audit_log to vpn_app;
