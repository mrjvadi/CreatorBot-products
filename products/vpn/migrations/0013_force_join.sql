-- Forced join: the channels and groups a customer joins before buying (or
-- before using the bot at all). Off until the owner switches the feature on. A
-- previous release does not read the table.
create table locks (
    instance_id text    not null default vpn_current_instance(),
    id          bigint  generated always as identity,
    chat_id     bigint  not null check (chat_id <> 0),
    title       text    not null default '' check (char_length(title) <= 64),
    url         text    not null default '' check (url = '' or url ~ '^(https://|tg://)[^ ]+$'),
    link_source text    not null default 'own' check (link_source in ('own', 'bot')),
    active      boolean not null default true,
    position    integer not null default 0,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, chat_id)
);

alter table locks enable row level security;
alter table locks force row level security;
create policy locks_tenant on locks
    using      (instance_id = vpn_current_instance())
    with check (instance_id = vpn_current_instance());
grant select, insert, update, delete on locks to vpn_app;
