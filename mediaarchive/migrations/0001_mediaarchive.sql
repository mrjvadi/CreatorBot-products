-- 0001_mediaarchive.sql — the shared archive's schema. The runner wraps the
-- file in a transaction and the file is expand-only.

do $$
begin
    if not exists (select 1 from pg_roles where rolname = 'mediaarchive_app') then
        create role mediaarchive_app nologin;
    end if;
end $$;

-- One row per channel being archived.
create table sources (
    id                bigint generated always as identity primary key,
    handle            text        not null unique,
    account           text        not null,
    state             text        not null default 'running' check (state in ('running', 'paused')),
    rate_per_min      integer     not null default 6 check (rate_per_min between 1 and 60),
    -- newest source message id taken in; 0 until the first read
    cursor            bigint      not null default 0,
    -- oldest source message id taken in while walking back; 0 until it starts
    backfill_cursor   bigint      not null default 0,
    backfill_on       boolean     not null default true,
    backfill_until_id bigint      not null default 0,
    backfill_done     boolean     not null default false,
    pause_until       timestamptz,
    failures          integer     not null default 0,
    last_error        text        not null default '',
    error_notified    boolean     not null default false,
    updated_at        timestamptz not null default now()
);

-- The pipeline: one row per file found in a source post. A post that is a bot
-- link can yield several files (parts 0..n-1).
create table items (
    id            bigint generated always as identity primary key,
    source_id     bigint      not null references sources (id),
    post_id       bigint      not null,
    part          integer     not null default 0,
    state         text        not null default 'queued',
    step          text        not null default 'read',
    reason        text        not null default '',
    attempts      integer     not null default 0,
    confidence    integer     not null default 0,
    kind          text        not null default 'film',
    title         text        not null default '',
    year          integer     not null default 0,
    season        integer     not null default 0,
    episode       integer     not null default 0,
    quality       text        not null default '',
    post_text     text        not null default '',
    file_name     text        not null default '',
    file_mime     text        not null default '',
    file_size     bigint      not null default 0,
    fingerprint   text        not null default '',
    -- where the file message lives, and which message it is
    file_chat     text        not null default '',
    file_msg_id   bigint      not null default 0,
    -- the bot flow; the join links themselves are never stored
    bot           text        not null default '',
    bot_start     text        not null default '',
    flow_start_id bigint      not null default 0,
    flow_after_id bigint      not null default 0,
    flow_gate_id  bigint      not null default 0,
    flow_joined   integer     not null default 0,
    flow_rounds   integer     not null default 0,
    flow_until    timestamptz,
    transcript    text        not null default '',
    -- at-most-once: set before a Telegram write, cleared after its outcome
    flight_step   text        not null default '',
    flight_at     timestamptz,
    next_at       timestamptz not null default now(),
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (source_id, post_id, part)
);
create index items_work_idx on items (source_id, state, next_at, id);
create index items_fingerprint_idx on items (fingerprint) where fingerprint <> '';

-- The catalog products read.
create table assets (
    id          bigint generated always as identity primary key,
    asset       text        not null unique,
    item_id     bigint      not null unique references items (id),
    state       text        not null check (state in ('published', 'withdrawn')),
    reason      text        not null default '',
    kind        text        not null,
    title       text        not null,
    year        integer     not null default 0,
    season      integer     not null default 0,
    episode     integer     not null default 0,
    quality     text        not null default '',
    dedupe_key  text        not null,
    fingerprint text        not null default '',
    group_chat  bigint      not null,
    message_ids integer[]   not null,
    caption     text        not null default '',
    cursor      bigint      not null,
    updated_at  timestamptz not null default now()
);
create unique index assets_cursor_idx on assets (cursor);
create index assets_dedupe_idx on assets (dedupe_key) where state = 'published';
create index assets_fingerprint_idx on assets (fingerprint) where fingerprint <> '' and state = 'published';

-- Named counters. The catalog cursor is one: bumping it locks the row until
-- commit, so cursors become visible in the order they were taken and a reader
-- never skips an item that commits late.
create table counters (
    name  text   primary key,
    value bigint not null default 0
);
insert into counters (name) values ('catalog_cursor');

create table settings (
    key   text primary key,
    value text not null
);

-- What operators did through the panel.
create table audit (
    id      bigint generated always as identity primary key,
    at      timestamptz not null default now(),
    actor   bigint      not null,
    action  text        not null,
    subject text        not null default '',
    detail  text        not null default ''
);

grant select, insert, update, delete on sources, items, assets, counters, settings, audit to mediaarchive_app;

grant usage on all sequences in schema public to mediaarchive_app;
