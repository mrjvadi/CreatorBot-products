-- 0013: payments and subscriptions (Lane P, D-01 revised).
--
-- The renter sells paid access to the people who use their bot, with the
-- renter's OWN gateway credentials. Platform money is never involved: nothing
-- here talks to the wallet or to creator.
--
-- Same tenancy rules as 0001/0002: every table carries instance_id, RLS is
-- forced, and composite foreign keys keep one instance from referencing
-- another's rows (FK checks bypass RLS).
--
-- Amounts are integers in the currency's minor unit: IRT toman (0 decimals),
-- TON nanoton (9), TRON sun (6), XTR stars (0). Never floats.

begin;

-- ── plans ──────────────────────────────────────────────────────────────────
create table sub_plans (
    instance_id   text   not null default uploader_current_instance(),
    id            bigint generated always as identity,
    title         text   not null check (title <> '' and length(title) <= 60),
    price_minor   bigint not null check (price_minor > 0),
    currency      text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    duration_days int    not null check (duration_days > 0 and duration_days <= 3650),
    active        boolean not null default true,
    sort_order    int    not null default 0,
    created_at    timestamptz not null default now(),
    primary key (instance_id, id)
);
create index sub_plans_listing on sub_plans (instance_id, sort_order, id);

-- ── payments ───────────────────────────────────────────────────────────────
--
-- One row per attempt to buy a plan. status moves pending -> confirmed |
-- rejected | failed, and confirmed -> refunded; never anywhere else
-- (internal/pay enforces it, ConfirmPayment locks the row).
--
-- external_ref is the thing that must never credit twice: the gateway
-- authority / track id, the tx hash or card reference the user typed, or the
-- Telegram charge id. The partial unique index below is what makes a double
-- "I paid" click, or a replayed reference, a conflict instead of a second
-- subscription. A rejected or failed attempt frees its reference so the user
-- can correct a typo.
create table payments (
    instance_id  text   not null default uploader_current_instance(),
    id           bigint generated always as identity,
    telegram_id  bigint not null,
    plan_id      bigint not null,
    method       text   not null
        check (method in ('zarinpal', 'zibal', 'card', 'ton', 'tron', 'stars', 'grant')),
    currency     text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    amount_minor bigint not null check (amount_minor >= 0),
    status       text   not null default 'pending'
        check (status in ('pending', 'confirmed', 'rejected', 'failed', 'refunded')),
    authority    text   not null default '' check (length(authority) <= 128),
    external_ref text   not null default '' check (length(external_ref) <= 256),
    tx_hash      text   not null default '' check (length(tx_hash) <= 256),
    -- The code the user was trying to open, so a confirmation can hand it over.
    for_code     text   not null default '' check (length(for_code) <= 64),
    created_at   timestamptz not null default now(),
    decided_by   bigint,
    decided_at   timestamptz,
    primary key (instance_id, id),
    foreign key (instance_id, plan_id) references sub_plans (instance_id, id) on delete restrict
);
create unique index payments_ref_once on payments (instance_id, method, external_ref)
    where external_ref <> '' and status not in ('rejected', 'failed');
create index payments_by_status on payments (instance_id, status, created_at desc);
create index payments_by_user on payments (instance_id, telegram_id, created_at desc);

-- ── subscriptions ──────────────────────────────────────────────────────────
--
-- What the evidence provider reads. One row per (user, plan); buying again
-- extends expires_at instead of adding a row.
create table subscriptions (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    plan_id     bigint not null,
    starts_at   timestamptz not null default now(),
    expires_at  timestamptz not null,
    primary key (instance_id, telegram_id, plan_id),
    foreign key (instance_id, plan_id) references sub_plans (instance_id, id) on delete restrict
);
create index subscriptions_live on subscriptions (instance_id, expires_at);

-- ── gateway secrets ────────────────────────────────────────────────────────
--
-- The renter's merchant id / key, AES-256-GCM encrypted with a key from the
-- host's environment (UPLOADER_ENCRYPTION_KEY). Without the key a write is
-- refused: there is no plaintext fallback. The API never returns the value,
-- only whether one is set.
create table gateway_secrets (
    instance_id text  not null default uploader_current_instance(),
    method      text  not null check (method in ('zarinpal', 'zibal')),
    ciphertext  bytea not null check (length(ciphertext) > 0),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, method)
);

-- codes.entitlement is 'any' or 'plan:<id>'. There is deliberately NO CHECK on
-- the column: SaveCode (Lane 0's, shared) writes whatever the code carries, and
-- older tests and data use other strings. The shape is enforced where the
-- feature writes it (store.SetEntitlement, the API, the bot), and the reader
-- (pay.ParseEntitlement) treats anything else as never satisfied: fail closed.

-- ── tenancy ────────────────────────────────────────────────────────────────
do $$
declare
    t text;
begin
    foreach t in array array['sub_plans', 'payments', 'subscriptions', 'gateway_secrets']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format($p$
            create policy %I on %I
                using      (instance_id = uploader_current_instance())
                with check (instance_id = uploader_current_instance())
        $p$, t || '_tenant', t);
        execute format('grant select, insert, update, delete on %I to uploader_app', t);
    end loop;
end $$;
grant usage on all sequences in schema public to uploader_app;

commit;
