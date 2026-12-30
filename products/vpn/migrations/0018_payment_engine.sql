-- 0018_payment_engine.sql — payments move onto kit/payments.
-- Expand-only: new tables, new defaulted columns, a wider index and a trigger.
-- Orders, payments, the wallet and the settings rows stay, so the previous
-- version works after a rollback. docs/PAYMENTS-MOVE.md has the plan.
--
-- The text from "create table pay_methods" to the last grant is
-- kit/payments/schema.sql with one change: the card number of this bot has
-- always been free text.

create table pay_methods (
    instance_id          text        not null default vpn_current_instance(),
    id                   bigint      generated always as identity,
    kind                 text        not null check (char_length(kind) between 1 and 32),
    label                text        not null default '' check (char_length(label) <= 64),
    enabled              boolean     not null default false,
    position             integer     not null default 0,
    min_minor            bigint      not null default 0 check (min_minor >= 0),
    max_minor            bigint      not null default 0 check (max_minor >= 0),
    note                 text        not null default '' check (char_length(note) <= 500),
    config               jsonb       not null default '{}',
    secret               bytea,
    public_id            text        not null check (char_length(public_id) between 16 and 64),
    min_account_days     integer     not null default 0 check (min_account_days between 0 and 3650),
    auto_approve_minutes integer     not null default 0 check (auto_approve_minutes between 0 and 10080),
    version              bigint      not null default 1,
    -- the gateway refused the method's setup; the owner was told
    problem              text        not null default '' check (char_length(problem) <= 300),
    created_at           timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, kind),
    unique (instance_id, public_id)
);

create table pay_cards (
    instance_id     text        not null default vpn_current_instance(),
    id              bigint      generated always as identity,
    method_id       bigint      not null,
    number          text        not null check (char_length(number) between 1 and 64),
    holder          text        not null default '' check (char_length(holder) <= 64),
    bank            text        not null default '' check (char_length(bank) <= 64),
    daily_cap_minor bigint      not null default 0 check (daily_cap_minor >= 0),
    enabled         boolean     not null default true,
    position        integer     not null default 0,
    shown_at        timestamptz,
    created_at      timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, method_id, number),
    foreign key (instance_id, method_id) references pay_methods (instance_id, id) on delete cascade
);

create table pay_access (
    instance_id text        not null default vpn_current_instance(),
    method_id   bigint      not null,
    user_id     bigint      not null,
    mode        text        not null check (mode in ('allow', 'block')),
    note        text        not null default '' check (char_length(note) <= 300),
    by_id       bigint      not null default 0,
    at          timestamptz not null default now(),
    primary key (instance_id, method_id, user_id),
    foreign key (instance_id, method_id) references pay_methods (instance_id, id) on delete cascade
);

create table pay_details (
    instance_id     text        not null default vpn_current_instance(),
    payment_id      bigint      not null check (payment_id > 0),
    order_ref       text        not null check (char_length(order_ref) between 1 and 128),
    user_id         bigint      not null,
    kind            text        not null check (char_length(kind) between 1 and 32),
    method_id       bigint,
    card_id         bigint,
    price_minor     bigint      not null check (price_minor >= 0),
    currency        text        not null check (currency ~ '^[A-Z]{3,5}$'),
    asked_minor     bigint      not null check (asked_minor >= 0),
    asked_currency  text        not null,
    title           text        not null default '' check (char_length(title) <= 200),
    state           text        not null check (state in ('open','review','held','paid','failed','rejected','refunded')),
    reference       text        not null default '' check (char_length(reference) <= 256),
    receipt_file_id text        not null default '' check (char_length(receipt_file_id) <= 256),
    receipt_kind    text        not null default '' check (receipt_kind in ('', 'photo', 'document')),
    declined        boolean     not null default false,
    lapsed          boolean     not null default false,
    late            boolean     not null default false,
    token           text        not null default '' check (char_length(token) <= 64),
    provider_order  text        not null default '' check (char_length(provider_order) <= 64),
    provider_ref    text        not null default '' check (char_length(provider_ref) <= 256),
    paid_ref        text        not null default '' check (char_length(paid_ref) <= 256),
    page_url        text        not null default '' check (char_length(page_url) <= 2048),
    page_expires    timestamptz,
    provider_asked  bigint      not null default 0,
    kept            jsonb       not null default '{}',
    named           jsonb       not null default '[]',
    held_reason     text        not null default '' check (char_length(held_reason) <= 64),
    money_in        boolean     not null default false,
    -- a newer page replaced this one; it is still asked about
    superseded      boolean     not null default false,
    next_ask_at     timestamptz,
    ask_until       timestamptz,
    asking_until    timestamptz,
    asks            integer     not null default 0,
    test_mode       boolean     not null default false,
    cred_print      text        not null default '',
    auto_at         timestamptz,
    done_at         timestamptz,
    decided_by      bigint      not null default 0,
    decided_at      timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    primary key (instance_id, payment_id)
);
create unique index pay_details_token on pay_details (instance_id, token) where token <> '';
create unique index pay_details_provider_order on pay_details (instance_id, provider_order) where provider_order <> '';
-- the same receipt picture, hash or charge pays once; a rejected or failed
-- payment frees it
create unique index pay_details_reference on pay_details (instance_id, kind, reference)
    where reference <> '' and state in ('open', 'review', 'held', 'paid', 'refunded');
-- one transaction of a provider pays one payment
create unique index pay_details_paid_ref on pay_details (instance_id, kind, paid_ref) where paid_ref <> '';
create index pay_details_order on pay_details (instance_id, order_ref, kind);
create index pay_details_state on pay_details (instance_id, state, payment_id desc);
create index pay_details_user on pay_details (instance_id, user_id, payment_id desc);
create index pay_details_ask on pay_details (instance_id, next_ask_at) where next_ask_at is not null;
create index pay_details_sum on pay_details (instance_id, asked_minor, created_at) where kind = 'card';

create table pay_deposits (
    instance_id text        not null default vpn_current_instance(),
    id          bigint      generated always as identity,
    source      text        not null check (source in ('forapp', 'rikhtam')),
    external_id text        not null check (char_length(external_id) between 1 and 128),
    amount_rial bigint,
    bank        text        not null default '' check (char_length(bank) <= 64),
    sender      text        not null default '' check (char_length(sender) <= 64),
    body        text        not null default '' check (char_length(body) <= 2000),
    received_at timestamptz not null,
    status      text        not null check (status in ('matched', 'unmatched', 'ambiguous', 'ignored')),
    note        text        not null default '' check (char_length(note) <= 64),
    payment_id  bigint,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, source, external_id)
);
create index pay_deposits_status on pay_deposits (instance_id, status, id desc);

create table pay_events (
    instance_id text        not null default vpn_current_instance(),
    id          bigint      generated always as identity,
    payment_id  bigint      not null,
    kind        text        not null check (char_length(kind) between 1 and 32),
    actor       bigint      not null default 0,
    note        text        not null default '' check (char_length(note) <= 300),
    at          timestamptz not null default now(),
    primary key (instance_id, id)
);
create index pay_events_payment on pay_events (instance_id, payment_id, id);

do $$
declare t text;
begin
    foreach t in array array['pay_methods','pay_cards','pay_access','pay_details','pay_deposits','pay_events'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;
grant select, insert, update, delete on pay_methods, pay_cards, pay_access, pay_deposits to vpn_app;
grant select, insert, update on pay_details to vpn_app;
-- history: no update, no delete
grant select, insert on pay_events to vpn_app;
grant usage on all sequences in schema public to vpn_app;

-- ── the bot's own payments rows ───────────────────────────────────────────
-- gateway_kind names the provider of a 'gateway' row; notified claims the one
-- time a paid row is announced and delivered.
alter table payments
    add column gateway_kind text not null default '' check (char_length(gateway_kind) <= 32),
    add column notified     boolean not null default false;
-- two providers may hand out the same reference
drop index payments_reference_once;
create unique index payments_reference_once on payments (instance_id, method, gateway_kind, reference)
    where reference <> '' and status in ('pending', 'approved', 'refunded');

-- The previous version lets an admin approve any pending row that is not a
-- card without a receipt. A provider's payment is paid only when the engine
-- has settled it.
create function vpn_gateway_needs_engine() returns trigger language plpgsql as $$
begin
    if not exists (select 1 from pay_details d where d.instance_id = new.instance_id and d.payment_id = new.id
                   and d.state in ('paid', 'refunded')) then
        raise exception 'a gateway payment is approved by the payment engine only' using errcode = 'check_violation';
    end if;
    return new;
end $$;
create constraint trigger payments_gateway_approval after update of status on payments
    deferrable initially deferred
    for each row when (new.method = 'gateway' and new.status = 'approved' and old.status <> 'approved')
    execute function vpn_gateway_needs_engine();
