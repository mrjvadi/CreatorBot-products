-- 0023: series (a folder sold as a multi-episode set), and what buyers hold.
--
-- A series marks a folder: its episodes are the codes of that folder and of
-- the folders below it (the archive layout «سریال‌ها/<title>/فصل N»). Either
-- price may be NULL (not sold that way); both NULL means the series is free.
-- Prices are in `currency`, in its minor unit.
--
-- Expand-only: new tables and one new nullable column on payments.


create table series (
    instance_id         text   not null default uploader_current_instance(),
    id                  bigint generated always as identity,
    folder_id           text   not null,
    title               text   not null check (title <> '' and length(title) <= 120),
    description         text   not null default '' check (length(description) <= 1000),
    -- the cover photo, as the bot holds it (a file_id belongs to one token)
    cover_file_id       text,
    cover_unique_id     text,
    cover_fingerprint   text,
    currency            text   not null check (currency in ('IRT', 'TON', 'TRON', 'XTR')),
    price_series_minor  bigint check (price_series_minor is null or price_series_minor > 0),
    price_episode_minor bigint check (price_episode_minor is null or price_episode_minor > 0),
    sort_order          int    not null default 0,
    visible             boolean not null default true,
    created_at          timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, folder_id),
    foreign key (instance_id, folder_id) references folders (instance_id, id) on delete cascade,
    check ((cover_file_id is null) = (cover_unique_id is null) and (cover_file_id is null) = (cover_fingerprint is null))
);

-- What a buyer owns: the whole series (code_id NULL: every episode, present
-- and future) or one episode. payment_id says how it was paid for, and lets a
-- refund take exactly that back.
create table series_entitlements (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    series_id   bigint not null,
    code_id     text,
    -- how it was paid for: a payment (card, gateway, Stars) or a ledger row
    -- (the wallet); one of them
    payment_id  bigint,
    ledger_id   bigint,
    created_at  timestamptz not null default now(),
    foreign key (instance_id, series_id) references series (instance_id, id) on delete cascade,
    foreign key (instance_id, payment_id) references payments (instance_id, id) on delete restrict,
    foreign key (instance_id, ledger_id) references wallet_ledger (instance_id, id) on delete restrict,
    check ((payment_id is not null) <> (ledger_id is not null))
);
create unique index series_ent_whole on series_entitlements (instance_id, telegram_id, series_id) where code_id is null;
create unique index series_ent_episode on series_entitlements (instance_id, telegram_id, series_id, code_id) where code_id is not null;
create index series_ent_by_payment on series_entitlements (instance_id, payment_id) where payment_id is not null;

-- When a user last opened a series: episodes added after it are «جدید».
create table series_seen (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    series_id   bigint not null,
    seen_at     timestamptz not null default now(),
    primary key (instance_id, telegram_id, series_id),
    foreign key (instance_id, series_id) references series (instance_id, id) on delete cascade
);

-- One notice per (episode, whole-series buyer), ever: the row is written when
-- the notice is queued, so a retry or a second sweep cannot send it twice.
create table series_notices (
    instance_id text   not null default uploader_current_instance(),
    series_id   bigint not null,
    code_id     text   not null,
    telegram_id bigint not null,
    state       text   not null default 'queued' check (state in ('queued', 'sent', 'skipped')),
    created_at  timestamptz not null default now(),
    sent_at     timestamptz,
    primary key (instance_id, series_id, code_id, telegram_id),
    foreign key (instance_id, series_id) references series (instance_id, id) on delete cascade
);
create index series_notices_queue on series_notices (instance_id, created_at) where state = 'queued';

-- Episodes the series has already announced: a code gets one row when the
-- series first knew it, so «new episode» is a fact, not a guess from dates.
create table series_episodes (
    instance_id text   not null default uploader_current_instance(),
    series_id   bigint not null,
    code_id     text   not null,
    added_at    timestamptz not null default now(),
    primary key (instance_id, series_id, code_id),
    foreign key (instance_id, series_id) references series (instance_id, id) on delete cascade
);

alter table payments add column series_id bigint;
alter table payments add constraint payments_series_fk
    foreign key (instance_id, series_id) references series (instance_id, id) on delete restrict not valid;

do $$
declare
    t text;
begin
    foreach t in array array['series', 'series_entitlements', 'series_seen', 'series_notices', 'series_episodes']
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

