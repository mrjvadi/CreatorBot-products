-- 0015_subs.sql — subs: ordered groups of hosts over any panels, and the
-- accounts a service has on each panel. Expand-only: older bots never read
-- these; the single-panel columns of services stay the primary account.
create table subs (
    instance_id text        not null default vpn_current_instance(),
    id          bigint      generated always as identity,
    name        text        not null check (char_length(name) between 1 and 64),
    enabled     boolean     not null default true,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, name)
);

-- host_id null = the panel's own line of that inbound
create table sub_items (
    instance_id text    not null default vpn_current_instance(),
    id          bigint  generated always as identity,
    sub_id      bigint  not null,
    sort        integer not null default 0,
    config_id   integer not null,
    inbound     text    not null default '' check (char_length(inbound) <= 256),
    host_id     bigint,
    primary key (instance_id, id),
    foreign key (instance_id, sub_id) references subs (instance_id, id) on delete cascade,
    foreign key (instance_id, config_id) references configs (instance_id, id) on delete cascade,
    foreign key (instance_id, host_id) references config_hosts (instance_id, id) on delete cascade
);
create unique index sub_items_once on sub_items (instance_id, sub_id, config_id, inbound, coalesce(host_id, 0));

alter table products add column sub_id bigint,
    add constraint products_sub_fk foreign key (instance_id, sub_id) references subs (instance_id, id) on delete restrict not valid;
alter table services add column sub_id bigint,
    add constraint services_sub_fk foreign key (instance_id, sub_id) references subs (instance_id, id) on delete restrict not valid;

-- counted: bytes of this period; last_remote: the panel's counter when last
-- read; applied: what the panel was last told; links: the last lines it gave.
create table service_accounts (
    instance_id text        not null default vpn_current_instance(),
    service_id  bigint      not null,
    panel_id    integer     not null,
    username    text        not null check (username ~ '^[a-z0-9_]{3,32}$'),
    made        boolean     not null default false,
    tries       integer     not null default 0 check (tries >= 0),
    counted     bigint      not null default 0 check (counted >= 0),
    last_remote bigint      not null default 0 check (last_remote >= 0),
    read_at     timestamptz,
    applied     jsonb       not null default '{}' check (pg_column_size(applied) <= 16384),
    reset_due   boolean     not null default false,
    revoke_due  boolean     not null default false,
    sub_url     text        not null default '' check (char_length(sub_url) <= 1024),
    links       jsonb       not null default '[]' check (pg_column_size(links) <= 131072),
    links_at    timestamptz,
    last_error  text        not null default '' check (char_length(last_error) <= 32),
    next_try    timestamptz,
    written_at  timestamptz, -- when the panel was last told something
    primary key (instance_id, service_id, panel_id),
    foreign key (instance_id, service_id) references services (instance_id, id) on delete cascade,
    foreign key (instance_id, panel_id) references panels (instance_id, id) on delete restrict
);
create index service_accounts_by_panel on service_accounts (instance_id, panel_id);

do $$
declare t text;
begin
    foreach t in array array['subs', 'sub_items', 'service_accounts'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on subs, sub_items, service_accounts to vpn_app;
