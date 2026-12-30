-- 0011_storage_restore (Lane G): restore and backup history.
--
-- The storage-channel columns (code_items.storage_chat_id, storage_message_id)
-- already exist from 0005; the chat itself is the setting `storage.chat`.
-- Everything here is additive and order-independent: it only creates its own
-- objects.

begin;

-- One row per APPLIED restore (a dry-run changes nothing and is not recorded).
create table restore_runs (
    instance_id         text   not null default uploader_current_instance(),
    id                  bigint generated always as identity,
    -- the instance id written in the file; it is information only: rows always
    -- land in THIS instance, whatever the file says
    taken_from_instance text   not null default '' check (length(taken_from_instance) <= 200),
    -- the file's token fingerprint equals the running bot's
    token_match         boolean not null,
    policy              text   not null check (policy in ('skip', 'overwrite')),
    source              text   not null default 'panel' check (source in ('panel', 'bot')),
    codes_created       int    not null default 0 check (codes_created >= 0),
    codes_skipped       int    not null default 0 check (codes_skipped >= 0),
    codes_overwritten   int    not null default 0 check (codes_overwritten >= 0),
    -- items that cannot be delivered after this restore: their file_id belongs
    -- to another token and they have no copy in the storage channel
    items_stale         int    not null default 0 check (items_stale >= 0),
    -- items from another token that the storage channel will deliver by copy
    items_via_storage   int    not null default 0 check (items_via_storage >= 0),
    created_by          bigint not null,
    created_at          timestamptz not null default now(),
    primary key (instance_id, id)
);
create index restore_runs_by_time on restore_runs (instance_id, created_at desc);

-- One row per backup file produced (panel download or bot document).
create table backup_runs (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    source      text   not null default 'panel' check (source in ('panel', 'bot')),
    codes       int    not null default 0 check (codes >= 0),
    items       int    not null default 0 check (items >= 0),
    bytes       bigint not null default 0 check (bytes >= 0),
    created_by  bigint not null,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id)
);
create index backup_runs_by_time on backup_runs (instance_id, created_at desc);

do $$
declare
    t text;
begin
    foreach t in array array['restore_runs', 'backup_runs']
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
