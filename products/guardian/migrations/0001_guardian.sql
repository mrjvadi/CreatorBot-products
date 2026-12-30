-- 0001_guardian.sql — the guardian bot's schema. Every file is wrapped in a
-- transaction by the runner (no begin/commit here) and is expand-only.
--
-- Tenant isolation is enforced by Postgres: every table has instance_id, a
-- policy on guardian_current_instance() and FORCE ROW LEVEL SECURITY. The app
-- role (guardian_app, no BYPASSRLS, not the owner) identifies itself with
--   select set_config('guardian.instance', '<PRODUCT_INSTANCE_ID>', false)
-- once per connection; a connection that did not sees no rows.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'guardian_app') then
        create role guardian_app nologin;
    end if;
end $$;

create or replace function guardian_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('guardian.instance', true), '')
$$;

-- ── admins ────────────────────────────────────────────────────────────────
create table admins (
    instance_id    text   not null default guardian_current_instance(),
    telegram_id    bigint not null,
    is_owner       boolean not null default false,
    manage_targets boolean not null default false,
    manage_locks   boolean not null default false,
    manage_texts   boolean not null default false,
    manage_users   boolean not null default false,
    manage_admins  boolean not null default false,
    view_stats     boolean not null default true,
    added_by       bigint,
    created_at     timestamptz not null default now(),
    primary key (instance_id, telegram_id)
);

-- ── users ─────────────────────────────────────────────────────────────────
create table users (
    instance_id text   not null default guardian_current_instance(),
    telegram_id bigint not null,
    first_seen  timestamptz not null default now(),
    last_seen   timestamptz not null default now(),
    verified_at timestamptz,                 -- passed the robot check
    banned_at   timestamptz,
    banned_by   bigint,
    ban_reason  text not null default '' check (char_length(ban_reason) <= 200),
    primary key (instance_id, telegram_id)
);
create index users_seen on users (instance_id, last_seen desc);
create index users_banned on users (instance_id, banned_at) where banned_at is not null;

-- ── targets: where a guardian code can send people ────────────────────────
-- kind 'uploader': one of the customer's own uploader bots (instance_id is the
--   platform instance, chosen from the customer's list in the panel). People
--   are sent with a signed ticket. key_sealed is the pairing key, AES-256-GCM
--   (secretbox) bound to instance/username/key id; the guardian reads it back
--   to sign, so a hash would not do. Without GUARDIAN_ENCRYPTION_KEY no key is
--   ever written. connected_at is set when the owner's browser confirms the key
--   reached the uploader; NULL means "not connected yet".
-- kind 'external': any other bot, sent with a plain start link, no ticket.
create table targets (
    instance_id  text   not null default guardian_current_instance(),
    id           bigint generated always as identity,
    kind         text   not null check (kind in ('uploader', 'external')),
    label        text   not null check (char_length(label) between 1 and 64),
    bot_username text   not null check (bot_username ~ '^[a-z0-9_]{5,32}$'),
    uploader_instance text not null default '' check (char_length(uploader_instance) <= 64),
    key_id       integer check (key_id between 0 and 65535),
    key_sealed   bytea,
    connected_at timestamptz,
    enabled      boolean not null default true,
    created_at   timestamptz not null default now(),
    rotated_at   timestamptz,
    primary key (instance_id, id),
    unique (instance_id, bot_username),
    check ((kind = 'uploader') = (key_sealed is not null and key_id is not null and uploader_instance <> ''))
);

-- ── codes: guardian code -> something in a target ──────────────────────────
-- slug is the uploader code (kind uploader) or the start parameter (external,
-- may be empty). title is a snapshot for the panel. The guardian code is what
-- appears in the channel link; the slug never does.
create table codes (
    instance_id text   not null default guardian_current_instance(),
    id          bigint generated always as identity,
    code        text   not null check (code ~ '^[a-z0-9_-]{4,32}$'),
    target_id   bigint not null,
    slug        text   not null default '' check (slug ~ '^[A-Za-z0-9_-]{0,64}$'),
    title       text   not null default '' check (char_length(title) <= 120),
    entered     bigint not null default 0,
    sent        bigint not null default 0,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, code),
    foreign key (instance_id, target_id) references targets (instance_id, id) on delete cascade
);
create index codes_target on codes (instance_id, target_id);

-- ── locks: forced-join channels ────────────────────────────────────────────
create table locks (
    instance_id text   not null default guardian_current_instance(),
    id          bigint generated always as identity,
    chat_id     bigint not null check (chat_id <> 0),
    title       text   not null default '' check (char_length(title) <= 64),
    url         text   not null default '' check (url = '' or url ~ '^(https://|tg://)[^ ]+$'),
    active      boolean not null default true,
    position    integer not null default 0,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, chat_id)
);

-- ── settings: texts and switches, key -> value ─────────────────────────────
create table settings (
    instance_id text not null default guardian_current_instance(),
    key         text not null check (char_length(key) between 1 and 64),
    value       text not null check (char_length(value) <= 4000),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, key)
);

-- ── daily counters for the dashboard ───────────────────────────────────────
-- kind: entered | refused | sent. reason is '' for entered/sent.
create table stats_daily (
    instance_id text not null default guardian_current_instance(),
    day         date not null,
    kind        text not null check (kind in ('entered', 'refused', 'sent')),
    reason      text not null default '' check (char_length(reason) <= 32),
    target_id   bigint not null default 0,
    n           bigint not null default 0 check (n >= 0),
    primary key (instance_id, day, kind, reason, target_id)
);

-- ── RLS ───────────────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['admins','users','targets','codes','locks','settings','stats_daily'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = guardian_current_instance()) with check (instance_id = guardian_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on admins, users, targets, codes, locks, settings, stats_daily to guardian_app;
