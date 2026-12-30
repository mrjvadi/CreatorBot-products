-- 0002_money.sql — the wallet, receipts, and what the sales jobs remember.
-- Expand-only: new tables, new nullable or defaulted columns, new indexes.

-- ── wallet: one balance per (user, currency), append-only ledger ──────────
-- The shape is kit/wallet's (see its Schema doc). The CHECK on balance is the
-- last line of defence; every debit is also a conditional UPDATE.
create table wallet_balances (
    instance_id text   not null default vpn_current_instance(),
    telegram_id bigint not null,
    currency    text   not null check (currency ~ '^[A-Z]{3,5}$'),
    balance     bigint not null default 0 check (balance >= 0),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, telegram_id, currency)
);

create table wallet_ledger (
    instance_id   text   not null default vpn_current_instance(),
    id            bigint generated always as identity,
    telegram_id   bigint not null,
    currency      text   not null check (currency ~ '^[A-Z]{3,5}$'),
    delta         bigint not null check (delta <> 0),
    balance_after bigint not null check (balance_after >= 0),
    reason        text   not null check (reason in ('topup', 'purchase', 'refund', 'admin_adjust')),
    payment_id    bigint,
    ref           text   not null default '' check (char_length(ref) <= 128),
    actor         bigint,
    note          text   not null default '' check (char_length(note) <= 300),
    created_at    timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, payment_id) references payments (instance_id, id) on delete restrict,
    -- an adjustment says who and why
    check (reason <> 'admin_adjust' or (note <> '' and actor is not null))
);
-- One top-up credit, one purchase debit and one refund per payment, whatever
-- retries or races reach the store.
create unique index wallet_ledger_once on wallet_ledger (instance_id, payment_id, reason) where payment_id is not null;
create index wallet_ledger_by_user on wallet_ledger (instance_id, telegram_id, id desc);

-- ── payments: receipt photo, Stars amount, one use per receipt ────────────
-- reference holds 'photo:<file_unique_id>' for a receipt and the Telegram
-- charge id for Stars; the index refuses the same picture or charge twice
-- while the payment is alive (a rejected one frees its reference).
alter table payments
    add column receipt_file_id text check (receipt_file_id is null or char_length(receipt_file_id) <= 256),
    add column receipt_kind    text not null default '' check (receipt_kind in ('', 'photo', 'document')),
    add column stars           bigint check (stars is null or stars > 0);
create unique index payments_reference_once on payments (instance_id, method, reference)
    where reference <> '' and status in ('pending', 'approved', 'refunded');
create index payments_by_status on payments (instance_id, status, created_at desc);

-- ── the messages that show a payment, edited when it is decided ───────────
create table payment_messages (
    instance_id text   not null default vpn_current_instance(),
    payment_id  bigint not null,
    chat_id     bigint not null,
    message_id  bigint not null,
    role        text   not null check (role in ('user', 'admin')),
    media       boolean not null default false,
    created_at  timestamptz not null default now(),
    primary key (instance_id, payment_id, chat_id, message_id),
    foreign key (instance_id, payment_id) references payments (instance_id, id) on delete cascade
);

-- ── orders: find the ones that still need work ────────────────────────────
create index orders_open on orders (instance_id, status, id) where status in ('pending', 'paid');

-- ── services: one order, at most one service (V2); reminder memory ────────
alter table services
    add column order_id         bigint,
    add column reminded_expiry  boolean not null default false,
    add column reminded_volume  boolean not null default false;
create unique index services_one_per_order on services (instance_id, order_id) where order_id is not null;

alter table users add column tg_username text not null default '' check (char_length(tg_username) <= 64);

-- ── RLS and grants ────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['wallet_balances', 'wallet_ledger', 'payment_messages'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update on wallet_balances to vpn_app;
-- append-only: the app can neither rewrite nor erase a ledger row
grant select, insert on wallet_ledger to vpn_app;
grant select, insert, update, delete on payment_messages to vpn_app;
