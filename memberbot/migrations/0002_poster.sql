-- 0002_poster.sql: what a pool bot is for, and what posting through helpers
-- needs (SPEC-POSTER.md). Expand-only.

-- A bot without a row is a member bot only.
create table pool_roles (
    bot_id bigint      primary key check (bot_id > 0),
    member boolean     not null default true,
    poster boolean     not null default false,
    set_by bigint      not null,
    set_at timestamptz not null default now(),
    check (member or poster)
);

create table poster_settings (
    one     boolean primary key default true check (one),
    enabled boolean not null
);

create table poster_caps (
    bot_id     bigint      not null,
    -- Custom emoji in text and as a button icon are recorded apart: Telegram
    -- decides each, and drops either without saying.
    scope      text        not null check (scope in ('groups', 'channels', 'groups_icon', 'channels_icon')),
    value      text        not null check (value in ('yes', 'no')),
    checked_at timestamptz not null,
    primary key (bot_id, scope)
);

create table poster_chats (
    bot_id     bigint      not null,
    chat_id    bigint      not null check (chat_id < 0),
    type       text        not null,
    title      text        not null default '',
    username   text        not null default '',
    can_post   boolean     not null,
    added_by   bigint      not null default 0,
    updated_at timestamptz not null default now(),
    primary key (bot_id, chat_id)
);
create index poster_chats_by_adder on poster_chats (added_by);

create table poster_starts (
    bot_id  bigint      not null,
    user_id bigint      not null,
    at      timestamptz not null default now(),
    primary key (bot_id, user_id)
);

create table poster_instances (
    instance    text        primary key,
    key_hash    bytea       not null,
    enrolled_at timestamptz not null default now()
);

-- reply is null while the request runs.
create table poster_requests (
    instance   text        not null,
    request_id text        not null,
    reply      jsonb,
    created_at timestamptz not null default now(),
    primary key (instance, request_id)
);

create table poster_posts (
    chat_id    bigint      not null,
    message_id bigint      not null,
    instance   text        not null,
    bot_id     bigint      not null,
    has_media  boolean     not null default false,
    created_at timestamptz not null default now(),
    deleted_at timestamptz,
    primary key (chat_id, message_id)
);
create index poster_posts_recent on poster_posts (bot_id, created_at);

-- A start link waiting for its person. Only the hash of the code is kept.
create table poster_codes (
    code_hash  bytea       primary key,
    instance   text        not null,
    user_id    bigint      not null,
    bot_id     bigint      not null,
    content    jsonb       not null,
    expires_at timestamptz not null,
    used_at    timestamptz
);

grant select, insert, update on poster_settings, poster_caps, poster_starts, poster_instances, poster_posts
    to memberbot_app;
grant select, insert, update, delete on pool_roles, poster_chats, poster_requests, poster_codes to memberbot_app;
