-- 0007_security_ops.sql — read-only admins, API tokens, backups, the
-- replacement address of a panel and link-sharing alerts. Expand-only.

-- A restriction, not a permission: this admin sees what their flags allow and
-- changes nothing.
alter table admins add column read_only boolean not null default false;

-- The address shown to customers instead of the panel's own (empty = off), and
-- the address it replaces (empty = the panel's host).
alter table panels
    add column link_host text not null default '' check (char_length(link_host) <= 255),
    add column link_from text not null default '' check (char_length(link_from) <= 255);

-- Only the SHA-256 of a token is kept; prefix lets its owner recognise it.
create table api_tokens (
    instance_id  text   not null default vpn_current_instance(),
    id           bigint generated always as identity,
    name         text   not null check (char_length(name) between 1 and 64),
    prefix       text   not null check (char_length(prefix) <= 16),
    hash         bytea  not null check (octet_length(hash) = 32),
    perms        text[] not null default '{}',
    read_only    boolean not null default true,
    created_by   bigint not null,
    created_at   timestamptz not null default now(),
    expires_at   timestamptz,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    primary key (instance_id, id),
    unique (instance_id, hash)
);

-- One row per instance. The passphrase is sealed with the product's key.
create table backup_config (
    instance_id       text  primary key default vpn_current_instance(),
    passphrase_sealed bytea,
    every_hours       integer not null default 0 check (every_hours between 0 and 168),
    last_attempt_at   timestamptz,
    last_sent_at      timestamptz,
    last_error        text not null default '' check (last_error in ('', 'build', 'too_big', 'send'))
);

-- The last alert of a service, so it is raised at most once a day.
create table share_alerts (
    instance_id text    not null default vpn_current_instance(),
    service_id  bigint  not null,
    addresses   integer not null check (addresses >= 0),
    alerted_at  timestamptz not null,
    primary key (instance_id, service_id),
    foreign key (instance_id, service_id) references services (instance_id, id) on delete cascade
);

do $$
declare t text;
begin
    foreach t in array array['api_tokens', 'backup_config', 'share_alerts'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

-- a token is revoked, never erased: the audit log keeps naming it
grant select, insert, update on api_tokens to vpn_app;
grant select, insert, update on backup_config to vpn_app;
grant select, insert, update, delete on share_alerts to vpn_app;
