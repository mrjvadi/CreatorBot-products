-- 0004_sub_page.sql — the branded subscription page (package W2).
-- Expand-only: one nullable column, one new table, one new partial index.

-- The unguessable token of a service's public page. NULL until the first time
-- it is needed (an admin opens the service); a new token replaces the old
-- one, which then answers 404 like any unknown token.
alter table services add column sub_token text check (sub_token is null or sub_token ~ '^[A-Za-z0-9_-]{32}$');
create unique index services_sub_token on services (instance_id, sub_token) where sub_token is not null;

-- One row per instance: how the page looks. The logo is stored already
-- re-encoded (PNG, at most 300 KB), never as uploaded.
create table sub_page (
    instance_id text primary key default vpn_current_instance(),
    brand       text not null default '' check (char_length(brand) <= 40),
    look        text not null default 'light' check (look in ('light', 'glass', 'night', 'custom')),
    accent      text not null default '' check (accent = '' or accent ~ '^#[0-9a-fA-F]{6}$'),
    background  text not null default '' check (background = '' or background ~ '^#[0-9a-fA-F]{6}$'),
    foreground  text not null default '' check (foreground = '' or foreground ~ '^#[0-9a-fA-F]{6}$'),
    support_url text not null default '' check (char_length(support_url) <= 200),
    logo        bytea check (logo is null or octet_length(logo) <= 307200),
    updated_at  timestamptz not null default now()
);

alter table sub_page enable row level security;
alter table sub_page force row level security;
create policy sub_page_tenant on sub_page
    using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance());
grant select, insert, update, delete on sub_page to vpn_app;
