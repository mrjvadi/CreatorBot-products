-- 0001_promo.sql — the promo bot's schema. Every file is wrapped in a
-- transaction by the runner (no begin/commit here) and is expand-only.
--
-- Tenant isolation is enforced by Postgres: every table has instance_id, a
-- policy on promo_current_instance() and FORCE ROW LEVEL SECURITY. The app
-- role (promo_app, no BYPASSRLS, not the owner) identifies itself with
--   select set_config('promo.instance', '<PRODUCT_INSTANCE_ID>', false)
-- once per connection; a connection that did not sees no rows.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'promo_app') then
        create role promo_app nologin;
    end if;
end $$;

create or replace function promo_current_instance()
returns text language sql stable as $$
    select nullif(current_setting('promo.instance', true), '')
$$;

-- ── admins ────────────────────────────────────────────────────────────────
create table admins (
    instance_id  text   not null default promo_current_instance(),
    telegram_id  bigint not null,
    is_owner     boolean not null default false,
    can_ads      boolean not null default false,
    can_bots     boolean not null default false,
    can_stats    boolean not null default true,
    can_admins   boolean not null default false,
    can_settings boolean not null default false,
    added_by     bigint,
    created_at   timestamptz not null default now(),
    primary key (instance_id, telegram_id)
);

-- ── tags the owner puts on connected bots ────────────────────────────────
create table tags (
    instance_id text    not null default promo_current_instance(),
    id          integer generated always as identity,
    name        text    not null check (char_length(name) between 1 and 32),
    created_at  timestamptz not null default now(),
    primary key (instance_id, id)
);
create unique index tags_name on tags (instance_id, lower(name));

-- bot is the connected bot's link address.
create table bot_tags (
    instance_id text    not null default promo_current_instance(),
    bot         text    not null check (bot ~ '^[a-z2-7]{26}$'),
    tag_id      integer not null,
    primary key (instance_id, bot, tag_id),
    foreign key (instance_id, tag_id) references tags (instance_id, id) on delete cascade
);

-- A short number per connected bot: invite-link names are limited to 32
-- characters, an address alone takes 26.
create table bot_nums (
    instance_id text    not null default promo_current_instance(),
    bot         text    not null check (bot ~ '^[a-z2-7]{26}$'),
    num         integer generated always as identity,
    primary key (instance_id, bot),
    unique (instance_id, num)
);

-- ── join-button ads ───────────────────────────────────────────────────────
-- chat_id 0: a plain link with no chat behind it. windows is a json array of
-- {days, from, to} (Tehran minutes); an empty array means always. starts_ms /
-- ends_ms are unix milliseconds, 0 = none. version is bumped by every change
-- so a second editor is refused instead of overwriting the first.
create table ads (
    instance_id      text    not null default promo_current_instance(),
    id               integer generated always as identity,
    chat_id          bigint  not null default 0 check (chat_id <= 0),
    title            text    not null check (char_length(title) between 1 and 128),
    url              text    not null check (url ~ '^https://[^ ]+$' and char_length(url) <= 512),
    label            text    not null check (char_length(label) between 1 and 64),
    style            text    not null default 'default' check (style in ('default', 'primary', 'success')),
    mandatory        boolean not null default false,
    target_kind      text    not null default 'all' check (target_kind in ('all', 'tags', 'bots')),
    windows          jsonb   not null default '[]' check (jsonb_typeof(windows) = 'array'),
    starts_ms        bigint  not null default 0 check (starts_ms >= 0),
    ends_ms          bigint  not null default 0 check (ends_ms >= 0),
    priority         integer not null default 0 check (priority between 0 and 100),
    stop_after_joins integer not null default 0 check (stop_after_joins >= 0),
    state            text    not null default 'draft' check (state in ('draft', 'active', 'paused', 'ended')),
    ended_reason     text    not null default '' check (ended_reason in ('', 'date', 'joins', 'manual')),
    version          bigint  not null default 1,
    created_by       bigint  not null default 0,
    created_at       timestamptz not null default now(),
    updated_at       timestamptz not null default now(),
    ended_at         timestamptz,
    primary key (instance_id, id),
    check ((state = 'ended') = (ended_reason <> '')),
    check (not mandatory or chat_id < 0)
);
create index ads_state on ads (instance_id, state);

-- Where an ad goes when target_kind is 'tags' (tag_id) or 'bots' (bot).
create table ad_targets (
    instance_id text    not null default promo_current_instance(),
    ad_id       integer not null,
    kind        text    not null check (kind in ('tag', 'bot')),
    tag_id      integer,
    bot         text    check (bot ~ '^[a-z2-7]{26}$'),
    check ((kind = 'tag') = (tag_id is not null) and (kind = 'bot') = (bot is not null)),
    foreign key (instance_id, ad_id) references ads (instance_id, id) on delete cascade,
    foreign key (instance_id, tag_id) references tags (instance_id, id) on delete cascade
);
create unique index ad_targets_tag on ad_targets (instance_id, ad_id, tag_id) where kind = 'tag';
create unique index ad_targets_bot on ad_targets (instance_id, ad_id, bot) where kind = 'bot';

-- The named invite link a ممبر made for one (ad, bot); name is p<ad>b<num>.
create table ad_invites (
    instance_id text    not null default promo_current_instance(),
    ad_id       integer not null,
    bot         text    not null check (bot ~ '^[a-z2-7]{26}$'),
    name        text    not null check (name ~ '^[a-z0-9_]{1,32}$'),
    url         text    not null check (url ~ '^https://[^ ]+$'),
    created_at  timestamptz not null default now(),
    primary key (instance_id, ad_id, bot),
    unique (instance_id, name),
    foreign key (instance_id, ad_id) references ads (instance_id, id) on delete cascade
);

-- What the ممبر last said per (day, ad, bot); written as absolute values so a
-- repeated poll changes nothing.
create table ad_daily_joins (
    instance_id text    not null default promo_current_instance(),
    day         date    not null,
    ad_id       integer not null,
    bot         text    not null check (bot ~ '^[a-z2-7]{26}$'),
    joined      integer not null default 0 check (joined >= 0),
    left_count  integer not null default 0 check (left_count >= 0),
    primary key (instance_id, day, ad_id, bot),
    foreign key (instance_id, ad_id) references ads (instance_id, id) on delete cascade
);

-- ── settings: key -> value ────────────────────────────────────────────────
create table settings (
    instance_id text not null default promo_current_instance(),
    key         text not null check (char_length(key) between 1 and 64),
    value       text not null check (char_length(value) <= 200),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, key)
);

-- ── pairing with the customer's other bots (kit/link) ─────────────────────
-- Provider side towards the bots that show the buttons; consumer side
-- towards the ممبر.
create table bot_links (
    instance_id     text        not null default promo_current_instance(),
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
    using (instance_id = promo_current_instance())
    with check (instance_id = promo_current_instance());
grant select, insert, update, delete on bot_links to promo_app;

-- ── RLS ───────────────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['admins','tags','bot_tags','bot_nums','ads','ad_targets','ad_invites','ad_daily_joins','settings'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on admins, tags, bot_tags, bot_nums, ads, ad_targets, ad_invites, ad_daily_joins, settings to promo_app;
