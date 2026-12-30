-- 0025: a lock where a join request is enough.
--
-- Telegram sends chat_join_request only to a bot that is an administrator with
-- the invite-users right, so the switch is refused for any other chat. The
-- request link is kept apart from the lock's ordinary link: switching off (or
-- rolling back to a binary that does not know the columns) leaves the ordinary
-- link exactly as it was.
--
-- A stored request is not a membership: it is never counted as a join.
-- Telegram does not report a declined or withdrawn request, so a row stays
-- until the person is seen to leave or be banned.


alter table instance_locks
    add column join_request boolean not null default false,
    add column request_url  text    not null default ''
        check (request_url = '' or request_url ~ '^https://');

create table lock_join_requests (
    instance_id  text        not null default uploader_current_instance(),
    chat_id      bigint      not null,
    telegram_id  bigint      not null,
    requested_at timestamptz not null default now(),
    -- set once the person has been seen as a member: a later "not a member"
    -- then means they left.
    joined       boolean     not null default false,
    primary key (instance_id, chat_id, telegram_id)
);

alter table lock_join_requests enable row level security;
alter table lock_join_requests force row level security;
create policy lock_join_requests_tenant on lock_join_requests
    using      (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on lock_join_requests to uploader_app;

