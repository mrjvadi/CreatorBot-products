-- 0002: who uses the bot, and broadcasts to them.
--
-- Everything the admin panel's "members", "broadcast" and "stats" pages need
-- and the first migration did not have. Same tenancy rules as 0001: every
-- table carries instance_id, RLS is forced, and composite foreign keys keep
-- one instance from referencing another's rows (FK checks bypass RLS).

begin;

-- ── users ──────────────────────────────────────────────────────────────────
--
-- One row per person who has ever talked to this bot. Kept minimal on
-- purpose: the id and when they were around. No names, no usernames — the
-- panel shows ids, and what it needs to answer is "how many, how active,
-- who can still be reached", not "who is this".
create table users (
    instance_id   text   not null default uploader_current_instance(),
    telegram_id   bigint not null,
    first_seen_at timestamptz not null default now(),
    last_seen_at  timestamptz not null default now(),
    -- Set when Telegram says the user blocked the bot (403). Cleared when
    -- they come back. A blocked user is skipped by broadcasts; sending to
    -- them costs a request and earns a 403.
    blocked_at    timestamptz,
    primary key (instance_id, telegram_id)
);
create index users_by_last_seen on users (instance_id, last_seen_at desc);

-- ── broadcasts ─────────────────────────────────────────────────────────────
--
-- A broadcast is a row, and the send loop is a loop over rows: the cursor is
-- the last telegram_id sent, so a restart resumes where it stopped instead
-- of sending everyone the message twice.
create table broadcasts (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    text        text   not null check (text <> '' and length(text) <= 4000),
    -- An optional single button under the message.
    button_title text not null default '',
    button_url   text not null default ''
        check (button_url = '' or button_url ~ '^(https://|tg://)'),
    -- Seconds after sending the bot deletes the message again; 0 keeps it.
    auto_delete_after_s int not null default 0
        check (auto_delete_after_s >= 0 and auto_delete_after_s <= 172800),
    status text not null default 'queued'
        check (status in ('queued', 'running', 'done', 'cancelled')),
    created_by  bigint not null,
    created_at  timestamptz not null default now(),
    started_at  timestamptz,
    finished_at timestamptz,
    -- Progress. total is fixed when the broadcast starts; the rest count up.
    total   int not null default 0 check (total >= 0),
    sent    int not null default 0 check (sent >= 0),
    failed  int not null default 0 check (failed >= 0),
    blocked int not null default 0 check (blocked >= 0),
    cursor  bigint not null default 0,
    primary key (instance_id, id)
);
create index broadcasts_open on broadcasts (instance_id, created_at)
    where status in ('queued', 'running');

-- Messages a broadcast sent, kept only when the broadcast auto-deletes, so
-- the sweep knows what to delete. A broadcast that keeps its messages
-- writes nothing here.
create table broadcast_messages (
    instance_id  text   not null default uploader_current_instance(),
    broadcast_id bigint not null,
    telegram_id  bigint not null,
    message_id   bigint not null,
    sent_at      timestamptz not null default now(),
    delete_at    timestamptz not null,
    deleted_at   timestamptz,
    primary key (instance_id, broadcast_id, telegram_id),
    foreign key (instance_id, broadcast_id) references broadcasts (instance_id, id) on delete cascade
);
create index broadcast_messages_pending on broadcast_messages (instance_id, delete_at)
    where deleted_at is null;

-- ── tenancy ────────────────────────────────────────────────────────────────
do $$
declare
    t text;
begin
    foreach t in array array['users', 'broadcasts', 'broadcast_messages']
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

commit;
