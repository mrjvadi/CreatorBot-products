-- 0008: the lock library (Lane C of PARITY.md).
--
-- Until now a lock existed only as a chat id inside one code's
-- require_membership array, with its title and link in a `lock.<chat>`
-- setting. The old bot had instance-wide locks that gated every code, a
-- mandatory/optional mode, a member cap and plain link buttons. This table is
-- that library: one row per lock the renter keeps, independent of any code.
-- Per-code locks are unchanged; the two are merged by the gate.
--
--   kind  'chat'  a channel or group (chat_id). The bot checks membership.
--         'link'  a plain button (url). Telegram cannot say who followed a
--                 link, so a link lock can never block: it is optional only.
--   mode  'mandatory'  the user cannot get a file until they are a member.
--         'optional'   shown as a button, never blocks.
--
-- member_cap: stop after this many joins. Joins are counted from the real
-- `memberships` table (0004) from cap_from onwards, never from a counter that
-- could drift; the lock switches itself off the moment the count reaches the
-- cap (store.EnforceCap, one UPDATE, so exactly once under concurrency).

begin;

create table instance_locks (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    kind        text   not null check (kind in ('chat', 'link')),
    mode        text   not null default 'mandatory' check (mode in ('mandatory', 'optional')),
    chat_id     bigint,
    title       text   not null default '' check (length(title) <= 128),
    url         text   not null default ''
        check (url = '' or url ~ '^(https://|tg://)'),
    member_cap  int    check (member_cap is null or member_cap > 0),
    -- joins are counted from here; moved only by "reset progress".
    cap_from    timestamptz not null default now(),
    active      boolean not null default true,
    -- why it is off: '' (owner switched it off) or 'cap' (the cap was reached).
    off_reason  text   not null default '' check (off_reason in ('', 'cap')),
    created_by  bigint not null default 0,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, id),
    constraint instance_locks_shape check (
        (kind = 'chat' and chat_id is not null and chat_id <> 0)
        or (kind = 'link' and chat_id is null and url <> '')),
    -- a link cannot be verified, so it cannot be mandatory or capped.
    constraint instance_locks_link_optional check (kind = 'chat' or (mode = 'optional' and member_cap is null))
);
-- one library row per chat.
create unique index instance_locks_by_chat on instance_locks (instance_id, chat_id) where chat_id is not null;
create index instance_locks_active on instance_locks (instance_id, active);

-- Leave notices already sent, so a person who leaves is told once and a
-- flapping join/leave does not message them every time.
create table lock_notifications (
    instance_id text   not null default uploader_current_instance(),
    chat_id     bigint not null,
    telegram_id bigint not null,
    notified_at timestamptz not null default now(),
    primary key (instance_id, chat_id, telegram_id)
);

do $$
declare
    t text;
begin
    foreach t in array array['instance_locks', 'lock_notifications']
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
