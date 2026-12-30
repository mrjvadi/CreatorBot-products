-- 0001_platformbots.sql: what the platform keeps about its own bots. Every
-- file is wrapped in a transaction by the runner and is expand-only.
--
-- One database, one tenant per platform bot ('creator', 'wallet', 'ads'):
-- Row-Level Security on platformbots_current_instance(), as in every product.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'platformbots_app') then
        create role platformbots_app nologin;
    end if;
end $$;

create function platformbots_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('platformbots.instance', true), '')
$$;

create table settings (
    instance_id text        not null default platformbots_current_instance(),
    key         text        not null,
    value       text        not null,
    updated_at  timestamptz not null default now(),
    primary key (instance_id, key)
);

-- from_history: taken from the platform's older records; the person has not
-- started this bot since, so nothing says the bot can reach them.
create table users (
    instance_id  text        not null default platformbots_current_instance(),
    user_id      bigint      not null check (user_id > 0),
    first_seen   timestamptz not null,
    last_seen    timestamptz not null,
    from_history boolean     not null default false,
    primary key (instance_id, user_id)
);
create index users_recent on users (instance_id, from_history, last_seen desc, user_id);

-- Append only: the app role cannot change or delete a line.
create table audit (
    instance_id text        not null default platformbots_current_instance(),
    id          bigint      generated always as identity,
    at          timestamptz not null default now(),
    actor       bigint      not null,
    action      text        not null,
    detail      text        not null default '',
    primary key (instance_id, id)
);

do $$
declare t text;
begin
    foreach t in array array['settings', 'users', 'audit'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = platformbots_current_instance()) with check (instance_id = platformbots_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on settings to platformbots_app;
grant select, insert, update on users to platformbots_app;
grant select, insert on audit to platformbots_app;
