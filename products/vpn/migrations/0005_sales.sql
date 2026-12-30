-- 0005_sales.sql — sales settings: discount codes, free trial, custom plan and
-- referral. Expand-only: nullable or defaulted columns, new tables, new indexes.

-- ── orders keep what they were sold for ───────────────────────────────────
-- base_minor null = no discount: the base is amount_minor itself.
alter table orders
    add column base_minor       bigint  check (base_minor is null or base_minor >= 0),
    add column discount_minor   bigint  not null default 0 check (discount_minor >= 0),
    add column discount_code_id integer,
    add column discount_code    text    not null default '' check (char_length(discount_code) <= 32);
create index orders_held on orders (instance_id, created_at) where status = 'pending' and discount_code_id is not null;

-- ── services: trials and custom plans ─────────────────────────────────────
alter table services
    add column is_trial    boolean not null default false,
    add column custom_gb   integer check (custom_gb is null or custom_gb between 1 and 100000),
    add column custom_days integer check (custom_days is null or custom_days between 1 and 3650);

-- ── users: who invited them, set only when the row is created ─────────────
alter table users add column invited_by bigint check (invited_by is null or (invited_by > 0 and invited_by <> telegram_id));
create index users_by_inviter on users (instance_id, invited_by) where invited_by is not null;

-- ── discount codes ────────────────────────────────────────────────────────
-- code is stored upper-cased. Exactly one of percent and amount_minor. An
-- amount or a smallest order belongs to one currency. 0 = no limit.
create table discount_codes (
    instance_id     text    not null default vpn_current_instance(),
    id              integer generated always as identity,
    code            text    not null check (code ~ '^[A-Z0-9_-]{2,32}$'),
    percent         integer check (percent is null or percent between 1 and 100),
    amount_minor    bigint  check (amount_minor is null or amount_minor > 0),
    currency        text    not null default '' check (currency = '' or currency ~ '^[A-Z]{3,5}$'),
    max_uses        integer not null default 0 check (max_uses >= 0),
    per_user        integer not null default 1 check (per_user >= 0),
    min_order_minor bigint  not null default 0 check (min_order_minor >= 0),
    expires_at      timestamptz,
    enabled         boolean not null default true,
    created_at      timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, code),
    check ((percent is null) <> (amount_minor is null)),
    check (currency <> '' or (amount_minor is null and min_order_minor = 0))
);

-- One row per order that reserved a use; released_at set = given back. A code
-- with any row cannot be deleted.
create table discount_uses (
    instance_id text    not null default vpn_current_instance(),
    order_id    bigint  not null,
    code_id     integer not null,
    user_id     bigint  not null,
    created_at  timestamptz not null default now(),
    released_at timestamptz,
    primary key (instance_id, order_id),
    foreign key (instance_id, order_id) references orders (instance_id, id) on delete restrict,
    foreign key (instance_id, code_id) references discount_codes (instance_id, id) on delete restrict
);
create index discount_uses_live on discount_uses (instance_id, code_id, user_id) where released_at is null;

-- ── free trial claims ─────────────────────────────────────────────────────
-- A claim without a service_id is being made (or was abandoned); a claim that
-- failed is deleted, which gives it back.
create table trial_claims (
    instance_id text    not null default vpn_current_instance(),
    id          bigint  generated always as identity,
    user_id     bigint  not null,
    panel_id    integer,
    username    text    not null default '' check (char_length(username) <= 32),
    service_id  bigint,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, user_id) references users (instance_id, telegram_id) on delete restrict
);
create index trial_claims_by_user on trial_claims (instance_id, user_id);

-- ── referral rewards: at most one per order ───────────────────────────────
create table referral_rewards (
    instance_id    text   not null default vpn_current_instance(),
    order_id       bigint not null,
    inviter_id     bigint not null,
    invitee_id     bigint not null,
    amount_minor   bigint not null check (amount_minor > 0),
    currency       text   not null check (currency ~ '^[A-Z]{3,5}$'),
    created_at     timestamptz not null default now(),
    reversed_at    timestamptz,
    reversed_minor bigint not null default 0 check (reversed_minor >= 0 and reversed_minor <= amount_minor),
    primary key (instance_id, order_id),
    foreign key (instance_id, order_id) references orders (instance_id, id) on delete restrict
);
create index referral_by_inviter on referral_rewards (instance_id, inviter_id);

-- ── RLS and grants ────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['discount_codes', 'discount_uses', 'trial_claims', 'referral_rewards'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on discount_codes, trial_claims to vpn_app;
-- a use or a reward is released or reversed, never erased
grant select, insert, update on discount_uses, referral_rewards to vpn_app;
