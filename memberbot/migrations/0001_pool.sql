-- 0001_pool.sql: the bots the operator adds to the pool, what was done to them,
-- and which chats the pool is asked about. Expand-only.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'memberbot_app') then
        create role memberbot_app nologin;
    end if;
end $$;

-- A removed bot keeps its row; its token is wiped.
create table pool_bots (
    bot_id     bigint      primary key check (bot_id > 0),
    username   text        not null,
    token      bytea,
    suggest    boolean     not null default true,
    added_by   bigint      not null,
    added_at   timestamptz not null default now(),
    removed_by bigint,
    removed_at timestamptz,
    check ((removed_at is null) = (token is not null))
);

-- Append only: the app role cannot change or delete a line.
create table pool_audit (
    id       bigint      generated always as identity primary key,
    at       timestamptz not null default now(),
    actor    bigint      not null,
    action   text        not null,
    bot_id   bigint      not null,
    username text        not null
);

create table pool_demand (
    chat_id bigint      not null,
    caller  text        not null,
    last_at timestamptz not null,
    primary key (chat_id, caller)
);
create index pool_demand_recent on pool_demand (last_at);

grant select, insert, update on pool_bots to memberbot_app;
grant select, insert on pool_audit to memberbot_app;
grant select, insert, update on pool_demand to memberbot_app;
