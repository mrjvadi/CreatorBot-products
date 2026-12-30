-- 0004: what a membership lock actually did.
--
-- A lock is a promise to a channel owner: "people who want this file will
-- join you". The owner wants to know whether it is kept — how many came, and
-- how many are still there. The bot already asks Telegram on every download
-- attempt; this table remembers the answer per (chat, person), so the panel
-- can count instead of asking Telegram ten thousand times.
--
-- One row per chat and person on this instance. joined_at is the first time
-- they were seen as a member; member is what the last check said, and
-- checked_at when. "Inside now" = member; "joined" = joined_at set; "left" =
-- joined but not member. A person who was checked and never joined is a row
-- with joined_at null: they were sent to the channel and did not go.

begin;

create table memberships (
    instance_id text        not null default uploader_current_instance(),
    chat_id     bigint      not null,
    telegram_id bigint      not null,
    joined_at   timestamptz,
    member      boolean     not null default false,
    checked_at  timestamptz not null default now(),
    first_seen  timestamptz not null default now(),
    primary key (instance_id, chat_id, telegram_id)
);
create index memberships_by_chat on memberships (instance_id, chat_id, member);

alter table memberships enable row level security;
alter table memberships force row level security;
create policy memberships_tenant on memberships
    using      (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on memberships to uploader_app;

commit;
