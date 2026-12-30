-- 0001_member.sql — the member bot's schema. Every file is wrapped in a
-- transaction by the runner (no begin/commit here) and is expand-only.
--
-- Tenant isolation is enforced by Postgres: every table has instance_id, a
-- policy on member_current_instance() and FORCE ROW LEVEL SECURITY. The app
-- role (member_app, no BYPASSRLS, not the owner) identifies itself with
--   select set_config('member.instance', '<PRODUCT_INSTANCE_ID>', false)
-- once per connection; a connection that did not sees no rows.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'member_app') then
        create role member_app nologin;
    end if;
end $$;

create or replace function member_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('member.instance', true), '')
$$;

-- ── admins ────────────────────────────────────────────────────────────────
create table admins (
    instance_id     text   not null default member_current_instance(),
    telegram_id     bigint not null,
    is_owner        boolean not null default false,
    can_channels    boolean not null default false,
    can_bots        boolean not null default false,
    can_stats       boolean not null default true,
    can_admins      boolean not null default false,
    can_settings    boolean not null default false,
    added_by        bigint,
    created_at      timestamptz not null default now(),
    primary key (instance_id, telegram_id)
);

-- ── channels the bot administers ──────────────────────────────────────────
-- state 'lost': the bot lost admin (or the invite right); answers about the
-- chat are 'unknown' until it recovers. reason says why, for the owner.
-- The rights are what the bot last saw about itself in the chat.
create table channels (
    instance_id          text   not null default member_current_instance(),
    chat_id              bigint not null check (chat_id < 0),
    title                text   not null default '' check (char_length(title) <= 128),
    username             text   not null default '' check (username = '' or username ~ '^[A-Za-z0-9_]{4,32}$'),
    invite_url           text   not null default '' check (invite_url = '' or invite_url ~ '^https://[^ ]+$'),
    state                text   not null default 'ok' check (state in ('ok', 'lost')),
    reason               text   not null default '' check (reason in ('', 'removed', 'not_admin', 'no_invite_right')),
    is_admin             boolean not null default false,
    can_invite_users     boolean not null default false,
    can_post_messages    boolean not null default false,
    can_edit_messages    boolean not null default false,
    can_delete_messages  boolean not null default false,
    accept_requests      boolean not null default true,
    added_by             bigint not null,
    lost_at              timestamptz,
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now(),
    primary key (instance_id, chat_id),
    check ((state = 'lost') = (reason <> ''))
);

-- ── join requests (events only: Telegram cannot list them) ────────────────
-- Forgotten when the user becomes a member, leaves or is kicked, and after
-- 30 days.
create table join_requests (
    instance_id text   not null default member_current_instance(),
    chat_id     bigint not null,
    user_id     bigint not null check (user_id > 0),
    at          timestamptz not null,
    link_name   text   not null default '' check (char_length(link_name) <= 32),
    primary key (instance_id, chat_id, user_id)
);
create index join_requests_age on join_requests (instance_id, at);

-- ── daily counters ────────────────────────────────────────────────────────
-- link_name '' is the channel's total; a non-empty name is the part that came
-- through that invite link (kind 'joined' only).
create table daily_counts (
    instance_id text   not null default member_current_instance(),
    day         date   not null,
    chat_id     bigint not null,
    kind        text   not null check (kind in ('joined', 'left', 'requested')),
    link_name   text   not null default '' check (char_length(link_name) <= 32),
    n           bigint not null default 0 check (n >= 0),
    primary key (instance_id, day, chat_id, kind, link_name),
    check (link_name = '' or kind = 'joined')
);

-- ── settings: key -> value ────────────────────────────────────────────────
create table settings (
    instance_id text not null default member_current_instance(),
    key         text not null check (char_length(key) between 1 and 64),
    value       text not null check (char_length(value) <= 200),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, key)
);

-- ── pairing with the customer's other bots (kit/link) ───────────────────
-- Provider side: this bot makes the keys; the sealed keys never leave the
-- database unsealed.
create table bot_links (
    instance_id     text        not null default member_current_instance(),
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
    using (instance_id = member_current_instance())
    with check (instance_id = member_current_instance());
grant select, insert, update, delete on bot_links to member_app;

-- ── RLS ───────────────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['admins','channels','join_requests','daily_counts','settings'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = member_current_instance()) with check (instance_id = member_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on admins, channels, join_requests, daily_counts, settings to member_app;
