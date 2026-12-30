-- 0012: user uploads with an admin approval queue (Lane H, D-03b).
--
-- A user sends a file; it waits in upload_requests until an admin approves it
-- (a code is made, in the same transaction) or rejects it (the file_id is
-- cleared, the row stays for the audit trail). Auto-approve is not built.
--
-- Independent of every other migration after 0001..0010 (it needs only
-- uploader_current_instance() and the codes table's shape through the code it
-- creates at run time), so it may be applied before or after 0013.
--
-- Same tenancy rules as 0001/0002: every table carries instance_id and RLS is
-- forced. There are no foreign keys: a request keeps the id and slug of the
-- code it made as plain text, so deleting that code later neither blocks nor
-- rewrites the history.

begin;

-- ── requests ───────────────────────────────────────────────────────────────
--
-- status moves pending -> approved | rejected, once. The CHECKs below make the
-- two guarantees of the feature part of the schema, not only of the code:
--   * an approved row always names the code it made;
--   * a rejected row never keeps its file_id (rejection is final: there is
--     nothing left to approve).
create table upload_requests (
    instance_id       text   not null default uploader_current_instance(),
    id                bigint generated always as identity,
    telegram_id       bigint not null,
    -- who they are, as Telegram told us when they sent it (the users table
    -- keeps no name); shown in the queue
    uploader_name     text   not null default '' check (length(uploader_name) <= 200),
    uploader_username text   not null default '' check (length(uploader_username) <= 64),
    kind              text   not null
        check (kind in ('document', 'photo', 'video', 'audio', 'voice', 'animation', 'video_note', 'sticker')),
    file_id           text   not null default '' check (length(file_id) <= 512),
    file_unique_id    text   not null check (file_unique_id <> '' and length(file_unique_id) <= 128),
    -- the token file_id belongs to (UP-05): another token's file cannot be sent
    token_fingerprint text   not null check (length(token_fingerprint) = 16),
    file_size         bigint not null check (file_size > 0),
    caption           text   not null default '' check (length(caption) <= 4096),
    caption_entities  jsonb  not null default '[]'::jsonb,
    status            text   not null default 'pending' check (status in ('pending', 'approved', 'rejected')),
    reject_reason     text   not null default '' check (reject_reason in ('', 'spam', 'inappropriate', 'duplicate', 'other')),
    code_id           text   not null default '' check (length(code_id) <= 64),
    code_slug         text   not null default '' check (length(code_slug) <= 64),
    decided_by        bigint,
    decided_at        timestamptz,
    created_at        timestamptz not null default now(),
    primary key (instance_id, id),
    check (status <> 'pending'  or (file_id <> '' and decided_by is null and decided_at is null and code_id = '')),
    check (status <> 'approved' or (file_id <> '' and code_id <> '' and code_slug <> '' and decided_by is not null and decided_at is not null)),
    check (status <> 'rejected' or (file_id = ''  and code_id = '' and decided_by is not null and decided_at is not null)),
    check (status = 'rejected' or reject_reason = '')
);

-- The same person sending the same file twice while the first still waits is
-- one request, not two (and the second consumes no quota).
create unique index upload_requests_one_pending_copy
    on upload_requests (instance_id, telegram_id, file_unique_id) where status = 'pending';

-- The pending queue, newest first, and its count for the cap and the panel.
create index upload_requests_pending on upload_requests (instance_id, id desc) where status = 'pending';
-- The history tabs.
create index upload_requests_by_status on upload_requests (instance_id, status, id desc);

-- ── daily quota ────────────────────────────────────────────────────────────
--
-- One row per person per UTC day. The bot takes a unit with a single
-- insert .. on conflict .. do update .. where count < cap, so two uploads at
-- cap-1 cannot both pass.
create table upload_quota (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    day         date   not null,
    count       int    not null check (count >= 0),
    primary key (instance_id, telegram_id, day)
);
create index upload_quota_by_day on upload_quota (instance_id, day);

-- ── upload bans ────────────────────────────────────────────────────────────
--
-- A person who may use the bot but not send it files. Separate from users.banned_at
-- (a full ban), which also stops uploads.
create table upload_bans (
    instance_id text   not null default uploader_current_instance(),
    telegram_id bigint not null,
    banned_by   bigint not null,
    reason      text   not null default '' check (length(reason) <= 200),
    created_at  timestamptz not null default now(),
    primary key (instance_id, telegram_id)
);

do $$
declare
    t text;
begin
    foreach t in array array['upload_requests', 'upload_quota', 'upload_bans']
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
