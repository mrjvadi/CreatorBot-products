-- 0002_invite_links.sql — the named invite links other bots asked for
-- (member.invite). Expand-only: one new table. The name is what Telegram
-- reports back on a join, so the daily counters can attribute joins to it.
create table invite_links (
    instance_id text   not null default member_current_instance(),
    chat_id     bigint not null check (chat_id < 0),
    name        text   not null check (name ~ '^[a-z0-9_]{1,32}$'),
    url         text   not null check (url ~ '^https://[^ ]+$'),
    created_at  timestamptz not null default now(),
    primary key (instance_id, chat_id, name)
);

alter table invite_links enable row level security;
alter table invite_links force row level security;
create policy invite_links_tenant on invite_links
    using (instance_id = member_current_instance())
    with check (instance_id = member_current_instance());
grant select, insert, update, delete on invite_links to member_app;
