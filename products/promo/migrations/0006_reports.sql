-- 0006: lasting reports (products/kit/runreport), archive instead of delete,
-- and limits of campaigns. Expand-only: the released binary keeps working, and
-- what it deletes is kept too.

-- ── reports with an ID ───────────────────────────────────────────────────
create table report_runs (
    instance_id  text not null default promo_current_instance(),
    id           text not null,
    subject      text not null,
    label        text not null default '',
    detail       text not null default '',
    started_at   timestamptz not null default now(),
    counted_from timestamptz not null default now(),
    ended_at     timestamptz,
    end_reason   text not null default '',
    max_members  integer not null default 0 check (max_members >= 0),
    max_viewers  integer not null default 0 check (max_viewers >= 0),
    start_at     timestamptz,
    end_at       timestamptz,
    viewers      integer not null default 0,
    shows        bigint not null default 0,
    members      integer not null default 0,
    shared       boolean not null default false,
    last_ok_at   timestamptz not null default now(),
    primary key (instance_id, id)
);
create unique index report_runs_live on report_runs (instance_id, subject) where ended_at is null;
create index report_runs_list on report_runs (instance_id, started_at desc, id);
create table report_viewers (
    instance_id text not null default promo_current_instance(),
    run_id      text not null,
    user_id     bigint not null,
    first_at    timestamptz not null,
    last_at     timestamptz not null,
    shows       integer not null default 1,
    was_out     boolean not null default false,
    primary key (instance_id, run_id, user_id)
);
create table report_members (
    instance_id text not null default promo_current_instance(),
    id          bigint generated always as identity,
    run_id      text not null,
    user_id     bigint not null,
    joined_at   timestamptz not null,
    source      text not null,
    left_at     timestamptz,
    left_approx boolean not null default false,
    left_in_gap boolean not null default false,
    primary key (instance_id, id)
);
create unique index report_members_in on report_members (instance_id, run_id, user_id) where left_at is null;
create index report_members_user on report_members (instance_id, run_id, user_id);
create index report_members_time on report_members (instance_id, run_id, joined_at, id);
create table report_gaps (
    instance_id text not null default promo_current_instance(),
    id          bigint generated always as identity,
    run_id      text not null,
    valid_until timestamptz not null,
    found_at    timestamptz not null,
    by_user     bigint not null default 0,
    returned_at timestamptz,
    closed_at   timestamptz,
    phase       smallint not null default 1,
    cursor_id   bigint not null default 0,
    total       integer not null default 0,
    done        integer not null default 0,
    primary key (instance_id, id)
);
create unique index report_gaps_open on report_gaps (instance_id, run_id) where closed_at is null;

do $$
declare t text;
begin
    foreach t in array array['report_runs','report_viewers','report_members','report_gaps'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance())', t || '_tenant', t);
        -- The history is never deleted: the application has no right to.
        execute format('revoke all on %I from promo_app', t);
        execute format('grant select, insert, update on %I to promo_app', t);
    end loop;
end $$;

alter table report_runs add column lost integer not null default 0;
alter table report_runs add column lost_at timestamptz;
alter table report_gaps add column by_loss boolean not null default false;

-- ── join counts and invite links are kept for ever ───────────────────────
-- The application cannot delete them; 0007 takes off the keys that cascade.
revoke delete, truncate on ad_invites, ad_daily_joins from promo_app;

-- ── deleting is archiving ────────────────────────────────────────────────
alter table ads add column archived_at timestamptz;
alter table banners add column archived_at timestamptz;
alter table campaigns add column archived_at timestamptz;

-- An ad removed for good (the released binary does) is copied here first.
create table ad_history (
    instance_id text        not null default promo_current_instance(),
    ad_id       integer     not null,
    data        jsonb       not null,
    deleted_at  timestamptz not null default now(),
    primary key (instance_id, ad_id)
);

create function promo_keep_ad() returns trigger language plpgsql as $$
begin
    insert into ad_history (instance_id, ad_id, data) values (old.instance_id, old.id, to_jsonb(old))
        on conflict do nothing;
    return old;
end $$;
create trigger ads_keep before delete on ads for each row execute function promo_keep_ad();

-- ── campaign limits: a start and a number of sends ───────────────────────
-- count_reached marks a campaign that ended because its sends were all made;
-- ended_reason keeps the values the released binary knows.
alter table campaigns
    add column start_at      timestamptz,
    add column max_sends     integer not null default 0 check (max_sends >= 0),
    add column count_reached boolean not null default false;

-- ── what happened to every send, kept for ever ───────────────────────────
-- Reservations leave with their campaign or banner; this copy does not. The
-- database writes it, so sends of the released binary are recorded too.
create table banner_posts (
    instance_id    text        not null default promo_current_instance(),
    reservation_id bigint      not null,
    campaign_id    integer     not null,
    banner_id      integer     not null,
    chat_id        bigint      not null,
    campaign_name  text        not null default '',
    banner_name    text        not null default '',
    chat_title     text        not null default '',
    chat_username  text        not null default '',
    content        text        not null default '',
    scheduled_at   timestamptz not null,
    end_at         timestamptz not null,
    sent_at        timestamptz,
    ended_at       timestamptz,
    deleted        boolean     not null default false,
    main_id        bigint      not null default 0,
    messages       integer     not null default 0,
    state          text        not null,
    bot_left       boolean     not null default false,
    primary key (instance_id, reservation_id)
);
create index banner_posts_campaign on banner_posts (instance_id, campaign_id, scheduled_at desc);
create index banner_posts_banner on banner_posts (instance_id, banner_id, chat_id, scheduled_at desc);

create function promo_note_post() returns trigger language plpgsql as $$
declare
    ch        record;
    over      boolean := new.state in ('done', 'cut', 'cancelled', 'failed');
    live      boolean := new.state = 'live';
    took_down boolean;
begin
    select title, username, state into ch from channels where instance_id = new.instance_id and chat_id = new.chat_id;
    -- 1 and 2: the end of a cycle that deletes (jobs.CloseDel, jobs.CloseCut).
    took_down := new.state in ('done', 'cut') and exists (select 1 from jobs where instance_id = new.instance_id
        and reservation_id = new.id and kind = 'end_cycle' and arg in (1, 2) and state = 'running');
    insert into banner_posts as p (instance_id, reservation_id, campaign_id, banner_id, chat_id, campaign_name, banner_name,
        chat_title, chat_username, content, scheduled_at, end_at, sent_at, ended_at, main_id, messages, state, bot_left)
    values (new.instance_id, new.id, new.campaign_id, new.banner_id, new.chat_id,
        coalesce((select name from campaigns where instance_id = new.instance_id and id = new.campaign_id), ''),
        coalesce((select name from banners where instance_id = new.instance_id and id = new.banner_id), ''),
        coalesce(ch.title, ''), coalesce(ch.username, ''),
        coalesce((select content ->> 'text' from banners where instance_id = new.instance_id and id = new.banner_id), ''),
        new.scheduled_at, new.end_at, case when live then new.updated_at end, case when over then new.updated_at end,
        new.main_id, cardinality(new.posted_ids), new.state, over and ch.state = 'lost')
    on conflict (instance_id, reservation_id) do update set
        -- What was sent does not change once it is out.
        banner_id     = case when p.sent_at is null then excluded.banner_id else p.banner_id end,
        banner_name   = case when p.sent_at is null then excluded.banner_name else p.banner_name end,
        content       = case when p.sent_at is null then excluded.content else p.content end,
        campaign_name = case when p.sent_at is null then excluded.campaign_name else p.campaign_name end,
        chat_title    = case when p.sent_at is null then excluded.chat_title else p.chat_title end,
        chat_username = case when p.sent_at is null then excluded.chat_username else p.chat_username end,
        scheduled_at  = excluded.scheduled_at,
        end_at        = excluded.end_at,
        sent_at       = coalesce(p.sent_at, excluded.sent_at),
        ended_at      = case when over then coalesce(p.ended_at, excluded.ended_at) end,
        deleted       = p.deleted or took_down,
        main_id       = excluded.main_id,
        messages      = greatest(p.messages, excluded.messages),
        state         = excluded.state,
        bot_left      = p.bot_left or excluded.bot_left;
    return null;
end $$;
create trigger reservations_note after insert or update on reservations for each row execute function promo_note_post();

-- A send removed with its campaign or banner stays in the history, closed.
create function promo_close_post() returns trigger language plpgsql as $$
begin
    update banner_posts set ended_at = coalesce(ended_at, now()),
        state = case state when 'planned' then 'cancelled' when 'live' then 'cut' else state end
        where instance_id = old.instance_id and reservation_id = old.id;
    return old;
end $$;
create trigger reservations_close before delete on reservations for each row execute function promo_close_post();

do $$
declare t text;
begin
    foreach t in array array['ad_history', 'banner_posts'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance())', t || '_tenant', t);
        execute format('revoke all on %I from promo_app', t);
    end loop;
end $$;
grant select, insert on ad_history to promo_app;
grant select, insert, update on banner_posts to promo_app;
