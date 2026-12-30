-- 0005_bot_tokens.sql: the tokens of the platform's own bots, saved by the
-- operator. Expand-only.
--
-- Not a tenant table: one row per bot, read and written by the whole service,
-- because a token may belong to one bot only. Tokens are sealed
-- (kit/secretbox, PLATFORMBOT_TOKEN_KEY); no row holds a plain one.

-- sealed null: nothing saved, the services use their environment's token.
-- prev_*: what one tap goes back to; prev_sealed null with has_prev true is
-- the environment's token, and prev_bot_id is what was seen running then.
create table bot_tokens (
    bot           text        primary key check (bot in ('wallet', 'creator', 'ads', 'nil', 'monitor')),
    revision      bigint      not null default 0,
    sealed        bytea,
    bot_id        bigint      not null default 0,
    username      text        not null default '',
    saved_at      timestamptz,
    saved_by      bigint      not null default 0,
    has_prev      boolean     not null default false,
    prev_sealed   bytea,
    prev_bot_id   bigint      not null default 0,
    prev_username text        not null default ''
);

-- What each service says it runs.
create table bot_token_running (
    bot      text        not null,
    service  text        not null,
    bot_id   bigint      not null default 0,
    username text        not null default '',
    saved    boolean     not null default false,
    revision bigint      not null default 0,
    problem  text        not null default '',
    no_env   boolean     not null default false, -- nothing to go back to
    seen_at  timestamptz not null,
    primary key (bot, service)
);

-- Append only: who changed what. It never holds a token.
create table bot_token_events (
    id       bigint      generated always as identity primary key,
    at       timestamptz not null default now(),
    actor    bigint      not null,
    bot      text        not null,
    action   text        not null,
    bot_id   bigint      not null,
    username text        not null default ''
);

grant select, insert, update on bot_tokens, bot_token_running to platformbots_app;
grant select, insert on bot_token_events to platformbots_app;
