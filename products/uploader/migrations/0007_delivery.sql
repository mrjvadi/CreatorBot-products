-- 0007: delivery rendering (Lane B of PARITY.md).
--
-- One new table: the chats a code can be previewed in. Everything else Lane B
-- stores lives in columns migration 0005 already added (protect_content,
-- max_total_deliveries, caption_entities, covers, caption_above) or in the
-- settings table under these keys, which are validated in code, not here:
--
--   signature, signature_on, remove_links,
--   defaults.protect, defaults.autodel_min,
--   warn.text, warn.off, warn.keep
--
-- Same tenancy rules as every table: instance_id, forced RLS, one policy.

begin;

create table preview_chats (
    instance_id text   not null default uploader_current_instance(),
    chat_id     bigint not null check (chat_id <> 0),
    title       text   not null default '' check (length(title) <= 120),
    created_at  timestamptz not null default now(),
    primary key (instance_id, chat_id)
);

alter table preview_chats enable row level security;
alter table preview_chats force row level security;
create policy preview_chats_tenant on preview_chats
    using      (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on preview_chats to uploader_app;

commit;
