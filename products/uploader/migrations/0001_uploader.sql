-- 0001_uploader.sql — the uploader's schema, with tenant isolation enforced by
-- Postgres rather than remembered by the application.
--
-- One database serves every rented instance. Every table carries instance_id,
-- and Row-Level Security makes it impossible for a connection that has
-- identified itself as one instance to read or write another's rows — or, for
-- a connection that has not identified itself at all, to see anything.
--
-- The previous version filtered by instance_id in application code. That works
-- until one query forgets, and the distance between "one customer's files" and
-- "every customer's files" is exactly one forgotten WHERE. Here the database
-- does the remembering.
--
-- # How a connection identifies itself
--
--   select set_config('uploader.instance', '<PRODUCT_INSTANCE_ID>', false);
--
-- once per connection (pgxpool.AfterConnect). Every policy below reads it back
-- with current_setting('uploader.instance', true) — the second argument means
-- "NULL if unset, not an error", and instance_id = NULL matches no row. So a
-- connection that forgot to identify itself sees zero rows, not all of them.
--
-- # Two roles
--
--   uploader_owner  — runs migrations, owns the tables. Never used at runtime.
--   uploader_app    — what the running bot connects as. NOLOGIN group role;
--                     the operator creates a login role IN ROLE uploader_app.
--
-- The split matters because of one Postgres rule: the table owner bypasses RLS
-- unless FORCE ROW LEVEL SECURITY is set. It is set below, but the app should
-- not be the owner anyway — a bot that can ALTER its own tables is a bot that
-- can turn its own isolation off.

begin;

-- ── roles ─────────────────────────────────────────────────────────────────

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'uploader_app') then
        create role uploader_app nologin;
    end if;
end $$;

-- ── the tenant guard, as one function so every policy says the same thing ──

create or replace function uploader_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('uploader.instance', true), '')
$$;

create or replace function uploader_touch_updated_at()
returns trigger language plpgsql as $$
begin
    new.updated_at = now();
    return new;
end $$;

-- ── admins ────────────────────────────────────────────────────────────────
--
-- The renter (PRODUCT_OWNER) is the first admin and cannot be removed. Other
-- admins are added by an admin who holds manage_admins.

create table admins (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,

    -- Permissions as named flags rather than a level number: "level 2" means
    -- nothing to the person reading a log, and adding a permission between
    -- two levels is impossible.
    manage_codes    boolean not null default false,
    manage_settings boolean not null default false,
    manage_admins   boolean not null default false,
    broadcast       boolean not null default false,
    view_stats      boolean not null default true,

    is_owner   boolean     not null default false,
    added_by   bigint,
    created_at timestamptz not null default now(),

    primary key (instance_id, telegram_id)
);

-- Exactly one owner per instance.
create unique index admins_one_owner on admins (instance_id) where is_owner;

-- ── folders ───────────────────────────────────────────────────────────────

create table folders (
    instance_id text not null default uploader_current_instance(),
    id          text not null,
    slug        text not null check (slug ~ '^[A-Za-z0-9_-]{1,64}$'),
    title       text not null check (title <> ''),
    parent_id   text,
    created_at  timestamptz not null default now(),

    primary key (instance_id, id),
    unique (instance_id, slug),
    foreign key (instance_id, parent_id) references folders (instance_id, id)
);

-- ── codes ─────────────────────────────────────────────────────────────────
--
-- A code is the unit a user redeems. Its items are the Telegram messages that
-- get copied to them.

create table codes (
    instance_id text not null default uploader_current_instance(),
    id          text not null,

    -- The string a user types. Case-insensitive, so it is stored lowercased
    -- and the CHECK keeps it that way; uniqueness is per instance.
    slug  text not null check (slug = lower(slug) and slug ~ '^[a-z0-9_-]{1,64}$'),
    title text not null check (title <> ''),

    folder_id text,
    enabled   boolean not null default true,

    -- ── gates ──
    -- Chats the user must be a member of. Empty means no requirement.
    require_membership bigint[] not null default '{}',

    -- argon2id hash of the password, or NULL for none. Never the password.
    password_hash bytea,

    -- Per-user download cap; 0 means unlimited.
    max_downloads_per_user int not null default 0 check (max_downloads_per_user >= 0),

    -- After this, the code is refused. NULL means never.
    expires_at timestamptz,

    -- Seconds after delivery the bot deletes the message from the user's chat.
    -- 0 means keep. This is the "anti-filter" feature: content that must not
    -- sit in a chat history.
    auto_delete_after_s int not null default 0 check (auto_delete_after_s >= 0),

    -- Name of a platform entitlement a user must hold. NULL means free. The
    -- bot never learns what the entitlement costs or whether it was paid for;
    -- it asks "does this user hold it" and gets yes or no (UP-01).
    entitlement text check (entitlement is null or entitlement <> ''),

    created_by bigint not null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),

    primary key (instance_id, id),
    unique (instance_id, slug),
    foreign key (instance_id, folder_id) references folders (instance_id, id)
);

create table code_items (
    instance_id text not null default uploader_current_instance(),
    code_id     text not null,
    position    int  not null check (position >= 0),

    -- What Telegram gave us when the admin uploaded it. Kind is the message
    -- type (document, photo, video, audio, ...) so delivery knows which send
    -- method to use.
    kind    text not null check (kind <> ''),
    file_id text not null check (file_id <> ''),

    -- file_unique_id is stable across bots; file_id is not. Kept so that
    -- "is this the same file" can be answered even after a token change,
    -- when file_id cannot be.
    file_unique_id text not null check (file_unique_id <> ''),

    -- A file_id only works for the bot token that received it. This is the
    -- fingerprint of that token (never the token), checked at delivery so a
    -- renter who changed their token gets a clear message instead of an
    -- opaque Telegram error (UP-05).
    token_fingerprint text not null check (length(token_fingerprint) = 16),

    caption text not null default '',

    primary key (instance_id, code_id, position),
    foreign key (instance_id, code_id) references codes (instance_id, id) on delete cascade
);

create trigger codes_touch_updated_at
    before update on codes
    for each row execute function uploader_touch_updated_at();

-- ── password attempts ─────────────────────────────────────────────────────
--
-- The counter lives here, not in memory, so a container restart does not
-- reset it. And it is checked and advanced inside one transaction, after a
-- row lock, by the store — never read-compare-write (UP-03).

create table code_attempts (
    instance_id  text   not null default uploader_current_instance(),
    code_id      text   not null,
    telegram_id  bigint not null,
    failures     int    not null default 0 check (failures >= 0),
    locked_until timestamptz,

    -- When the last wrong guess happened, on the bot's clock (the same clock
    -- locked_until is on). Failures older than the longest lockout are
    -- forgiven, so someone who forgot a password last month and tries once
    -- today is not locked out on their first guess.
    last_failure_at timestamptz,

    updated_at   timestamptz not null default now(),

    primary key (instance_id, code_id, telegram_id),
    foreign key (instance_id, code_id) references codes (instance_id, id) on delete cascade
);

-- A note on the foreign keys in this schema. Every one of them is composite,
-- (instance_id, <id>), never <id> alone. That is not tidiness: a foreign-key
-- check runs with the referenced table's owner's rights and BYPASSES row-level
-- security. A plain FK on code_id could be satisfied by another instance's
-- code, and an attempts row would then exist pointing across the tenant line.
-- With instance_id in the key, the referenced row has to be in the same
-- instance, RLS or no RLS.

-- ── deliveries ────────────────────────────────────────────────────────────
--
-- One row per successful delivery, so max_downloads_per_user is a count, not a
-- counter that drifts.

create table deliveries (
    instance_id  text   not null default uploader_current_instance(),
    id           bigint generated always as identity,
    code_id      text   not null,
    telegram_id  bigint not null,
    delivered_at timestamptz not null default now(),

    -- The message ids sent, so auto-delete knows what to delete.
    message_ids bigint[] not null default '{}',

    primary key (instance_id, id),
    foreign key (instance_id, code_id) references codes (instance_id, id) on delete cascade
);

create index deliveries_per_user on deliveries (instance_id, code_id, telegram_id);

-- Scheduled deletions, for the anti-filter feature. A row here is a promise the
-- bot made to a user; it survives restarts because it is a row.
create index deliveries_pending_delete on deliveries (instance_id, delivered_at)
    where cardinality(message_ids) > 0;

-- ── settings ──────────────────────────────────────────────────────────────
--
-- Things an admin changes at runtime. The bot token and the platform-level
-- configuration come from PRODUCT_SETTINGS and are not here.

create table settings (
    instance_id text not null default uploader_current_instance(),
    -- Keys may carry a minus: a channel's chat id is negative, and the
    -- renter's lock settings are keyed "lock.<chat_id>". A check that
    -- forgot that refused every lock the first time it was tried.
    key         text not null check (key ~ '^[a-z0-9_.-]{1,64}$'),
    value       text not null,
    updated_at  timestamptz not null default now(),

    primary key (instance_id, key)
);

-- ── row-level security ────────────────────────────────────────────────────
--
-- Every table, the same policy. FORCE so the owner is bound too.

do $$
declare
    t text;
begin
    foreach t in array array['admins', 'folders', 'codes', 'code_items',
                             'code_attempts', 'deliveries', 'settings']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format($p$
            create policy %I on %I
                using      (instance_id = uploader_current_instance())
                with check (instance_id = uploader_current_instance())
        $p$, t || '_tenant', t);
        execute format('grant select, insert, update, delete on %I to uploader_app', t);
    end loop;
end $$;

grant usage on all sequences in schema public to uploader_app;
grant execute on function uploader_current_instance() to uploader_app;

commit;
