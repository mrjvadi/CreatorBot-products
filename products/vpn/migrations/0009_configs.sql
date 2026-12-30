-- 0009_configs.sql — every inbound (group, service, protocol) of every panel
-- is a row of its own, assigned to locations and categories. Expand-only:
-- panels.inbounds and location_panels stay and are kept written, because a bot
-- of an older version reads them. The rows for panels that existed before are
-- made by the bot at start (configs_adopted = false), per instance, so panels
-- an older version adds after this file ran are picked up too.
alter table panels
    add column configs_adopted   boolean     not null default false,
    add column multi_inbound     boolean     not null default false,
    add column configs_synced_at timestamptz;

create table configs (
    instance_id   text    not null default vpn_current_instance(),
    id            integer generated always as identity,
    panel_id      integer not null,
    remote_ref    text    not null check (char_length(remote_ref) between 1 and 256),
    title         text    not null default '' check (char_length(title) <= 128),
    detail        text    not null default '' check (char_length(detail) <= 512),
    protocol      text    not null default '' check (char_length(protocol) <= 32),
    network       text    not null default '' check (char_length(network) <= 32),
    security      text    not null default '' check (char_length(security) <= 32),
    port          integer not null default 0 check (port between 0 and 65535),
    -- what the panel says is inside: [{key, name, protocol, network, security, port, path, sni, …}]
    inbounds      jsonb   not null default '[]' check (pg_column_size(inbounds) <= 65536),
    enabled       boolean not null default false,
    seen_at       timestamptz,
    missing_since timestamptz,
    created_at    timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, panel_id, remote_ref),
    foreign key (instance_id, panel_id) references panels (instance_id, id) on delete cascade
);

create table config_locations (
    instance_id text    not null default vpn_current_instance(),
    config_id   integer not null,
    location_id integer not null,
    primary key (instance_id, config_id, location_id),
    foreign key (instance_id, config_id) references configs (instance_id, id) on delete cascade,
    foreign key (instance_id, location_id) references locations (instance_id, id) on delete cascade
);

-- no row = the config serves every category
create table config_categories (
    instance_id text    not null default vpn_current_instance(),
    config_id   integer not null,
    category_id integer not null,
    primary key (instance_id, config_id, category_id),
    foreign key (instance_id, config_id) references configs (instance_id, id) on delete cascade,
    foreign key (instance_id, category_id) references categories (instance_id, id) on delete cascade
);

-- hosts are this product's own, for every panel software; no panel's hosts are
-- read or written. inbound is the key inside the config's inbounds.
create table config_hosts (
    instance_id text    not null default vpn_current_instance(),
    id          bigint  generated always as identity,
    config_id   integer not null,
    inbound     text    not null default '' check (char_length(inbound) <= 256),
    sort        integer not null default 0,
    enabled     boolean not null default true,
    remark      text    not null check (char_length(remark) between 1 and 200),
    data        jsonb   not null default '{}' check (pg_column_size(data) <= 32768),
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, config_id) references configs (instance_id, id) on delete cascade
);
create index config_hosts_by_config on config_hosts (instance_id, config_id, sort, id);

create table service_configs (
    instance_id text    not null default vpn_current_instance(),
    service_id  bigint  not null,
    config_id   integer not null,
    primary key (instance_id, service_id, config_id),
    foreign key (instance_id, service_id) references services (instance_id, id) on delete cascade,
    foreign key (instance_id, config_id) references configs (instance_id, id) on delete cascade
);

do $$
declare t text;
begin
    foreach t in array array['configs', 'config_locations', 'config_categories', 'config_hosts', 'service_configs'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on configs, config_locations, config_categories, config_hosts, service_configs to vpn_app;
