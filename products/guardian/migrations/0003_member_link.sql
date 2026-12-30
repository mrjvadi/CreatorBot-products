-- 0003: pairing with the customer's ممبر bot (platform-contracts link/v1).
--
-- Expand-only: one new table, the DDL of products/kit/link/schema.sql with
-- this product's names. This bot is the consumer side: it stores the key the
-- ممبر made and asks it who is in a channel. Tenancy as in 0001: instance_id,
-- forced RLS, policy, grant. link.AssertSchema keeps it equal to the kit.

create table bot_links (
    instance_id     text        not null default guardian_current_instance(),
    address         text        not null check (address ~ '^[a-z2-7]{26}$'),
    product         text        not null check (product ~ '^[a-z0-9_-]{1,32}$'),
    role            text        not null check (role in ('provider', 'consumer')),
    username        text        not null default '' check (username ~ '^[A-Za-z0-9_]{0,32}$'),
    label           text        not null default '' check (char_length(label) <= 64),
    key_id          integer     not null check (key_id between 0 and 65535),
    key_sealed      bytea       not null,
    next_key_id     integer     check (next_key_id between 0 and 65535),
    next_key_sealed bytea,
    connected_at    timestamptz,
    last_seen_at    timestamptz,
    last_error      text        not null default '' check (char_length(last_error) <= 64),
    created_at      timestamptz not null default now(),
    rotated_at      timestamptz,
    primary key (instance_id, address),
    check ((next_key_id is null) = (next_key_sealed is null))
);

alter table bot_links enable row level security;
alter table bot_links force row level security;
create policy bot_links_tenant on bot_links
    using (instance_id = guardian_current_instance())
    with check (instance_id = guardian_current_instance());
grant select, insert, update, delete on bot_links to guardian_app;
