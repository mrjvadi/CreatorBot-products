-- 0004_banner_modes.sql — how long a banner stays, how its replies are shown,
-- and premium (custom emoji) text. Expand-only: defaulted columns, one table.
-- Old code ignores the new columns; their defaults are today's behaviour (the
-- banner stays for the whole cycle, replies come one after another, plain emoji).

alter table banners
    add column stay_full_cycle          boolean not null default true,
    add column lifetime_minutes         integer not null default 0 check (lifetime_minutes between 0 and 10080),
    add column reply_mode               text    not null default 'sequential' check (reply_mode in ('sequential', 'repeat')),
    add column repeat_every_minutes     integer not null default 0 check (repeat_every_minutes between 0 and 1440),
    add column repeat_delete_minutes    integer not null default 0 check (repeat_delete_minutes between 0 and 10080),
    add column premium                  boolean not null default false,
    -- What the admin sent, kept so a post can be rebuilt without custom emoji:
    -- {"text":"…","entities":[…],"caption":true|false}; empty when unknown.
    add column content                  jsonb   not null default '{}' check (jsonb_typeof(content) = 'object');

alter table banner_replies
    add column content jsonb not null default '{}' check (jsonb_typeof(content) = 'object');

-- ── whether this bot can post custom emoji in channels ───────────────────
-- One row per bot: the result of the last «بررسی پرمیوم» test.
create table bot_premium (
    instance_id text    not null default promo_current_instance() primary key,
    capable     boolean not null,
    chat_id     bigint  not null default 0,
    checked_at  timestamptz not null default now()
);

alter table bot_premium enable row level security;
alter table bot_premium force row level security;
create policy bot_premium_tenant on bot_premium
    using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance());
grant select, insert, update, delete on bot_premium to promo_app;
