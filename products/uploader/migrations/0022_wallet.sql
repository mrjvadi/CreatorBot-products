-- 0022: the wallet (account balance), and payments for things that are not a plan.
--
-- A user has one balance per (user, currency), in the currency's minor unit,
-- never negative (the CHECK is the last line of defence; every debit is also a
-- conditional UPDATE, so two purchases at once cannot overdraw). Every change
-- of a balance writes one row of wallet_ledger in the same transaction; the
-- ledger is append-only (the app role has no UPDATE or DELETE on it), so the
-- balance can always be re-derived as the sum of a user's rows.
--
-- Strictly expand-only: new tables, new defaulted columns. A purchase paid from
-- the balance has no payments row (the method list is a CHECK that cannot be
-- widened without a contract step); its ledger row is the record.


create table wallet_balances (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    currency    text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    balance     bigint not null default 0 check (balance >= 0),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, telegram_id, currency)
);

create table wallet_ledger (
    instance_id   text   not null default uploader_current_instance(),
    id            bigint generated always as identity,
    telegram_id   bigint not null,
    currency      text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    delta         bigint not null check (delta <> 0),
    balance_after bigint not null check (balance_after >= 0),
    reason        text   not null check (reason in ('topup', 'purchase', 'refund', 'admin_adjust', 'reversal')),
    -- the payment this row belongs to (a top-up, a wallet purchase, a refund)
    payment_id    bigint,
    -- what was bought: a code slug, "series:<id>", "plan:<id>"
    ref           text   not null default '' check (length(ref) <= 128),
    -- the admin behind an adjustment or a refund; NULL for the user's own action
    actor         bigint,
    note          text   not null default '' check (length(note) <= 300),
    created_at    timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, payment_id) references payments (instance_id, id) on delete restrict,
    -- an adjustment says why
    check (reason <> 'admin_adjust' or (note <> '' and actor is not null))
);
-- One top-up credit, one purchase debit and one refund per payment, whatever
-- retries or races reach the store: the backstop of "credits exactly once".
create unique index wallet_ledger_once on wallet_ledger (instance_id, payment_id, reason) where payment_id is not null;
create index wallet_ledger_by_user on wallet_ledger (instance_id, telegram_id, id desc);

-- A payment is still "an attempt to buy a plan" to every old reader, so the
-- new kinds keep a plan_id: a top-up, a series or an episode payment points at
-- the instance's hidden system plan (sub_plans.system), which no list shows and
-- no subscription ever uses. `kind` says what the payment is really for.
alter table sub_plans add column system boolean not null default false;
create unique index sub_plans_one_system on sub_plans (instance_id) where system;
alter table payments
    add column kind    text not null default 'plan' check (kind in ('plan', 'topup', 'series', 'episode')),
    -- the episode (code id) an 'episode' payment buys
    add column code_id text check (code_id is null or length(code_id) <= 64);

do $$
declare
    t text;
begin
    foreach t in array array['wallet_balances', 'wallet_ledger']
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
grant select, insert, update on wallet_balances to uploader_app;
-- append-only: no update, no delete
grant select, insert on wallet_ledger to uploader_app;
grant usage on all sequences in schema public to uploader_app;

