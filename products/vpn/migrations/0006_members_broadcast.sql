-- 0006_members_broadcast.sql — when a member was last seen and whether they
-- blocked the bot, broadcasts, and the tries of discount codes. Expand-only.

alter table users
    add column last_seen_at   timestamptz,
    add column bot_blocked_at timestamptz; -- Telegram refused a message; cleared when they write again

-- One row per message to many; see products/kit/broadcast for the shape.
create table broadcasts (
    instance_id  text   not null default vpn_current_instance(),
    id           bigint generated always as identity,
    client_key   text   not null check (char_length(client_key) between 1 and 64),
    audience     text   not null check (audience in ('all', 'active', 'expired', 'never')),
    body         text   not null check (body <> '' and char_length(body) <= 4000),
    button_title text   not null default '' check (char_length(button_title) <= 64),
    button_url   text   not null default '' check (button_url = '' or button_url ~ '^(https://|tg://)'),
    status       text   not null check (status in ('running', 'paused', 'done', 'cancelled')),
    reason       text   not null default '',
    wait_until   timestamptz,
    created_by   bigint not null,
    created_at   timestamptz not null default now(),
    finished_at  timestamptz,
    primary key (instance_id, id),
    unique (instance_id, client_key)
);
create unique index broadcasts_one_running on broadcasts (instance_id) where status = 'running';

create table broadcast_recipients (
    instance_id  text   not null default vpn_current_instance(),
    broadcast_id bigint not null,
    telegram_id  bigint not null,
    state        text   not null default 'pending' check (state in ('pending', 'sending', 'sent', 'failed', 'blocked', 'unknown')),
    primary key (instance_id, broadcast_id, telegram_id),
    foreign key (instance_id, broadcast_id) references broadcasts (instance_id, id) on delete restrict
);
create index broadcast_recipients_next on broadcast_recipients (instance_id, broadcast_id, state, telegram_id);

-- Wrong discount codes, kept only for the window they are counted in.
create table code_tries (
    instance_id text   not null default vpn_current_instance(),
    id          bigint generated always as identity,
    user_id     bigint not null,
    at          timestamptz not null,
    primary key (instance_id, id)
);
create index code_tries_by_user on code_tries (instance_id, user_id, at);

do $$
declare t text;
begin
    foreach t in array array['broadcasts', 'broadcast_recipients', 'code_tries'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update on broadcasts, broadcast_recipients to vpn_app;
grant select, insert, delete on code_tries to vpn_app;
