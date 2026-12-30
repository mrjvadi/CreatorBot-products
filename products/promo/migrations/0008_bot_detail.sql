-- What the other bots of the owner tell the promo bot about an ad: who was
-- shown its button, and (from the ممبر) who came in through its links and left.

-- When each bot last said it reports who it showed buttons to.
create table bot_sightings (
    instance_id text        not null default promo_current_instance(),
    bot         text        not null,
    seen_at     timestamptz not null,
    primary key (instance_id, bot)
);

-- Where the reading of each ممبر's stays stands.
create table member_feeds (
    instance_id text   not null default promo_current_instance(),
    member      text   not null,
    cursor      bigint not null default 0,
    primary key (instance_id, member)
);

do $$
declare t text;
begin
    foreach t in array array['bot_sightings', 'member_feeds'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance())', t || '_tenant', t);
        execute format('revoke all on %I from promo_app', t);
        execute format('grant select, insert, update on %I to promo_app', t);
    end loop;
end $$;

-- A link whose ممبر knows it was made for this bot.
alter table ad_invites add column claimed boolean not null default false;

-- A limit on the people who saw the button. views_reached marks an ad that
-- ended by it; ended_reason keeps the values the released binary knows.
alter table ads
    add column stop_after_views integer not null default 0 check (stop_after_views >= 0),
    add column views_reached    boolean not null default false;
