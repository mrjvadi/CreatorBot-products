-- 0004_buttons.sql: how the operator arranged each bot's buttons. The bot
-- declares its screens with its configuration request; the arrangement goes
-- back with the answer. Expand-only.

-- What the bot last said it has.
create table bot_declaration (
    instance_id text        not null default platformbots_current_instance(),
    declaration text        not null check (octet_length(declaration) <= 262144),
    updated_at  timestamptz not null default now(),
    primary key (instance_id)
);
alter table bot_declaration enable row level security;
alter table bot_declaration force row level security;
create policy bot_declaration_tenant on bot_declaration
    using (instance_id = platformbots_current_instance())
    with check (instance_id = platformbots_current_instance());
grant select, insert, update on bot_declaration to platformbots_app;

-- The tables of products/kit/bottext/schema.sql, for this product.
-- One row per instance: every save raises version, and a save that read an
-- older one is refused.
create table bot_text_state (
    instance_id text   not null default platformbots_current_instance(),
    version     bigint not null,
    primary key (instance_id)
);

create table bot_texts (
    instance_id text    not null default platformbots_current_instance(),
    key         text    not null check (char_length(key) between 1 and 128),
    value       text    check (octet_length(value) <= 16384),
    hidden      boolean not null default false,
    primary key (instance_id, key)
);

create table bot_text_history (
    instance_id text        not null default platformbots_current_instance(),
    id          bigint      generated always as identity,
    key         text        not null check (char_length(key) between 1 and 128),
    value       text        check (octet_length(value) <= 16384),
    hidden      boolean     not null,
    actor       bigint      not null,
    at          timestamptz not null default now(),
    primary key (instance_id, key, id)
);

create table bot_text_failures (
    instance_id text        not null default platformbots_current_instance(),
    key         text        not null check (char_length(key) between 1 and 128),
    reason      text        not null check (char_length(reason) <= 64),
    at          timestamptz not null default now(),
    primary key (instance_id, key)
);

alter table bot_text_state enable row level security;
alter table bot_text_state force row level security;
create policy bot_text_state_tenant on bot_text_state
    using (instance_id = platformbots_current_instance())
    with check (instance_id = platformbots_current_instance());
grant select, insert, update on bot_text_state to platformbots_app;

alter table bot_texts enable row level security;
alter table bot_texts force row level security;
create policy bot_texts_tenant on bot_texts
    using (instance_id = platformbots_current_instance())
    with check (instance_id = platformbots_current_instance());
grant select, insert, update, delete on bot_texts to platformbots_app;

alter table bot_text_history enable row level security;
alter table bot_text_history force row level security;
create policy bot_text_history_tenant on bot_text_history
    using (instance_id = platformbots_current_instance())
    with check (instance_id = platformbots_current_instance());
grant select, insert, delete on bot_text_history to platformbots_app;

alter table bot_text_failures enable row level security;
alter table bot_text_failures force row level security;
create policy bot_text_failures_tenant on bot_text_failures
    using (instance_id = platformbots_current_instance())
    with check (instance_id = platformbots_current_instance());
grant select, insert, update, delete on bot_text_failures to platformbots_app;
