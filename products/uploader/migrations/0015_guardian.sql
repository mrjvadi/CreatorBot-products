-- 0015: the guardian bot («ربات محافظ») connection.
--
-- A guardian is a separate product that sends users here with a signed
-- ticket (platform-contracts guard/v1). The ticket is checked with a pairing
-- key the owner's browser writes through PUT /api/guardian. One row per
-- guardian connected to this instance.
--
-- The key only lets someone skip the guardian; it gives no access to any data.
-- It is sealed (AES-256-GCM, same box as gateway_secrets) when the host has
-- UPLOADER_ENCRYPTION_KEY, and otherwise kept in key_plain, inside this same
-- RLS-protected row: a pairing must not fail only because the host has no
-- encryption key yet. Exactly one of the two columns is set. The key is never
-- logged, never returned by the API, and not part of a backup.
--
-- Tenancy as in 0001/0013: instance_id, forced RLS, policy, grants.
-- Expand-only: a new table.

create table guardian_links (
    instance_id       text   not null default uploader_current_instance(),
    guardian_username text   not null check (guardian_username ~ '^[a-z0-9_]{5,32}$'),
    key_id            int    not null check (key_id between 0 and 65535),
    key_sealed        bytea  check (key_sealed is null or length(key_sealed) > 0),
    key_plain         bytea  check (key_plain is null or length(key_plain) = 32),
    -- the uploader's own @username when the key arrived: tickets are signed
    -- for it, and it stays accepted after the bot is replaced (item 4).
    target_username   text   not null default '' check (length(target_username) <= 64),
    mode              text   not null default 'both' check (mode in ('both', 'guardian_only')),
    check_locks       boolean not null default true,
    connected_at      timestamptz not null default now(),
    updated_at        timestamptz not null default now(),
    primary key (instance_id, guardian_username),
    check ((key_sealed is null) <> (key_plain is null))
);

alter table guardian_links enable row level security;
alter table guardian_links force row level security;
create policy guardian_links_tenant on guardian_links
    using      (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on guardian_links to uploader_app;
