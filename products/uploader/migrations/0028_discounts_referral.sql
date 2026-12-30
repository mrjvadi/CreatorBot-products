-- 0028: discount codes and referral (kit/discount, kit/referral).
--
-- Both are off until the owner switches them on. A payment keeps what was
-- charged in amount_minor, as before; the two new columns only say what the
-- code took off. order_id names the order that holds a code or earned a
-- reward: "p:<payment id>" or "w:<wallet ledger id>".
--
-- Expand-only: new tables and defaulted or nullable columns. An older binary
-- ignores all of them.

alter table users add column invited_by bigint check (invited_by is null or (invited_by > 0 and invited_by <> telegram_id));
create index users_by_inviter on users (instance_id, invited_by) where invited_by is not null;

alter table payments
    add column discount_minor bigint not null default 0 check (discount_minor >= 0),
    add column discount_code  text   not null default '' check (length(discount_code) <= 32),
    -- the attempt was closed to free its code and the payer's money arrived afterwards
    add column code_lapsed    boolean not null default false;
create index payments_holding_code on payments (instance_id, created_at) where status = 'pending' and discount_code <> '';

create table discount_codes (
    instance_id     text    not null default uploader_current_instance(),
    id              integer generated always as identity,
    code            text    not null check (code ~ '^[A-Z0-9_-]{2,32}$'),
    percent         integer check (percent is null or percent between 1 and 100),
    amount_minor    bigint  check (amount_minor is null or amount_minor > 0),
    currency        text    not null default '' check (currency = '' or currency in ('IRT', 'TON', 'TRON', 'XTR')),
    max_uses        integer not null default 0 check (max_uses >= 0),
    per_user        integer not null default 1 check (per_user >= 0),
    min_order_minor bigint  not null default 0 check (min_order_minor >= 0),
    expires_at      timestamptz,
    enabled         boolean not null default true,
    created_at      timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, code),
    check ((percent is null) <> (amount_minor is null))
);

-- One row per order that reserved a use; released_at set = given back.
create table discount_uses (
    instance_id text    not null default uploader_current_instance(),
    order_id    text    not null check (length(order_id) <= 32),
    code_id     integer not null,
    user_id     bigint  not null,
    created_at  timestamptz not null default now(),
    released_at timestamptz,
    primary key (instance_id, order_id),
    foreign key (instance_id, code_id) references discount_codes (instance_id, id) on delete restrict
);
create index discount_uses_live on discount_uses (instance_id, code_id, user_id) where released_at is null;

-- The code a buyer applied to something not yet ordered.
create table discount_selections (
    instance_id text    not null default uploader_current_instance(),
    user_id     bigint  not null,
    target      text    not null check (length(target) <= 64),
    code_id     integer not null,
    created_at  timestamptz not null default now(),
    primary key (instance_id, user_id, target),
    foreign key (instance_id, code_id) references discount_codes (instance_id, id) on delete cascade
);

create table code_tries (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    user_id     bigint not null,
    at          timestamptz not null,
    primary key (instance_id, id)
);
create index code_tries_by_user on code_tries (instance_id, user_id);

create table referral_rewards (
    instance_id    text   not null default uploader_current_instance(),
    order_id       text   not null check (length(order_id) <= 32),
    inviter_id     bigint not null,
    invitee_id     bigint not null,
    amount_minor   bigint not null check (amount_minor > 0),
    currency       text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    created_at     timestamptz not null default now(),
    reversed_at    timestamptz,
    reversed_minor bigint not null default 0 check (reversed_minor >= 0 and reversed_minor <= amount_minor),
    primary key (instance_id, order_id)
);
create index referral_by_inviter on referral_rewards (instance_id, inviter_id);

do $$
declare
    t text;
begin
    foreach t in array array['discount_codes', 'discount_uses', 'discount_selections', 'code_tries', 'referral_rewards']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format($p$
            create policy %I on %I
                using      (instance_id = uploader_current_instance())
                with check (instance_id = uploader_current_instance())
        $p$, t || '_tenant', t);
    end loop;
end $$;
grant select, insert, update, delete on discount_codes, discount_selections, code_tries to uploader_app;
-- a use or a reward is released or reversed, never erased
grant select, insert, update on discount_uses, referral_rewards to uploader_app;
grant usage on all sequences in schema public to uploader_app;

-- A payer who says a picture they sent is not the receipt is not asked again
-- about the payments they had open then.
ALTER TABLE payments ADD COLUMN proof_declined boolean NOT NULL DEFAULT false;
