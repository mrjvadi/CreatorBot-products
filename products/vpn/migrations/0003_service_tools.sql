-- 0003_service_tools.sql — the admin's power tools on services (package W1).
-- Expand-only: new defaulted columns, one new table, new indexes.

alter table services
    add column note           text not null default '' check (char_length(note) <= 500),
    add column online_at      timestamptz,
    add column device_limit   integer check (device_limit is null or device_limit >= 0),
    add column sub_revoked_at timestamptz;

create index services_by_online on services (instance_id, online_at) where online_at is not null and status <> 'removed';

-- One row per (key, service): an admin action that moves money-like limits
-- (add GB, add days, reduce GB) carries a key, and a retry with the same key
-- finds the row and changes nothing.
create table service_actions (
    instance_id text   not null default vpn_current_instance(),
    key         text   not null check (char_length(key) between 8 and 128),
    service_id  bigint not null,
    action      text   not null check (char_length(action) <= 32),
    actor       bigint not null,
    created_at  timestamptz not null default now(),
    primary key (instance_id, key, service_id),
    foreign key (instance_id, service_id) references services (instance_id, id) on delete cascade
);

alter table service_actions enable row level security;
alter table service_actions force row level security;
create policy service_actions_tenant on service_actions
    using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance());
grant select, insert, delete on service_actions to vpn_app;
