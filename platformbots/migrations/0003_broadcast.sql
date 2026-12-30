-- 0003_broadcast.sql: messages to all users of a platform bot. Expand-only.
--
-- kit/broadcast's Feed, segmented. The app role cannot delete: every message
-- and its counts stay.

-- Telegram said the person cannot be reached; cleared when they use the bot.
alter table users add column blocked_at timestamptz;

create table broadcasts (
    instance_id         text    not null default platformbots_current_instance(),
    id                  bigint  generated always as identity,
    client_key          text    check (char_length(client_key) between 1 and 64),
    -- all: who has started the bot; history: also who is only known from the
    -- older records; test: the operator who wrote it.
    audience            text    not null default 'all' check (audience in ('all', 'history', 'test')),
    kind                text    not null default 'text',
    text                text    not null default '',
    button_title        text    not null default '',
    button_url          text    not null default '',
    auto_delete_after_s integer not null default 0,
    pin                 boolean not null default false,
    parse_html          boolean not null default false,
    src_chat_id         bigint,
    src_message_id      bigint,
    code_id             text,
    status              text    not null default 'queued'
        check (status in ('awaiting', 'ready', 'queued', 'running', 'done', 'cancelled', 'failed')),
    paused_at           timestamptz,
    created_by          bigint  not null,
    created_at          timestamptz not null default now(),
    started_at          timestamptz,
    finished_at         timestamptz,
    total               integer not null default 0,
    sent                integer not null default 0,
    failed              integer not null default 0,
    blocked             integer not null default 0,
    unknown             integer not null default 0,
    cursor              bigint  not null default 0,
    in_flight           bigint,
    delete_requested_at timestamptz,
    limited_until       timestamptz,
    last_error          text    not null default '',
    notify_chat         bigint,
    notify_message      bigint,
    primary key (instance_id, id),
    unique (instance_id, client_key)
);
create index broadcasts_open on broadcasts (instance_id, id) where status in ('queued', 'running');

create table broadcast_messages (
    instance_id  text   not null default platformbots_current_instance(),
    broadcast_id bigint not null,
    telegram_id  bigint not null,
    message_id   bigint not null,
    sent_at      timestamptz not null default now(),
    delete_at    timestamptz,
    deleted_at   timestamptz,
    primary key (instance_id, broadcast_id, telegram_id, message_id),
    foreign key (instance_id, broadcast_id) references broadcasts (instance_id, id)
);

do $$
declare t text;
begin
    foreach t in array array['broadcasts', 'broadcast_messages'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = platformbots_current_instance()) with check (instance_id = platformbots_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update on broadcasts, broadcast_messages to platformbots_app;
