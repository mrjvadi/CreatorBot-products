-- 0002_banners.sql — phase P2: banners posted in the customer's channels.
-- Expand-only: new tables, and two defaulted permission columns on admins.
-- Every table has instance_id, a policy on promo_current_instance() and
-- FORCE ROW LEVEL SECURITY, exactly like 0001.

alter table admins
    add column can_banners  boolean not null default false,
    add column can_channels boolean not null default false;

-- ── channels the bot administers (kit/channels keeps the shared columns) ──
create table channels (
    instance_id         text    not null default promo_current_instance(),
    chat_id             bigint  not null check (chat_id < 0),
    title               text    not null default '',
    username            text    not null default '',
    state               text    not null default 'ok' check (state in ('ok', 'lost')),
    reason              text    not null default '',
    is_admin            boolean not null default false,
    can_invite_users    boolean not null default false,
    can_post_messages   boolean not null default false,
    can_edit_messages   boolean not null default false,
    can_delete_messages boolean not null default false,
    member_count        integer not null default 0 check (member_count >= 0),
    counted_at          timestamptz,
    added_by            bigint  not null default 0,
    lost_at             timestamptz,
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    primary key (instance_id, chat_id)
);

-- Tags of channels form a tree; deleting a tag moves its children to the root.
create table channel_tags (
    instance_id text    not null default promo_current_instance(),
    id          integer generated always as identity,
    name        text    not null check (char_length(name) between 1 and 32),
    parent_id   integer check (parent_id is null or parent_id <> id),
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    foreign key (instance_id, parent_id) references channel_tags (instance_id, id) on delete set null (parent_id)
);
create unique index channel_tags_name on channel_tags (instance_id, coalesce(parent_id, 0), lower(name));

create table channel_tag_links (
    instance_id text    not null default promo_current_instance(),
    chat_id     bigint  not null,
    tag_id      integer not null,
    primary key (instance_id, chat_id, tag_id),
    foreign key (instance_id, chat_id) references channels (instance_id, chat_id) on delete cascade,
    foreign key (instance_id, tag_id) references channel_tags (instance_id, id) on delete cascade
);

-- Link buttons added under the OTHER posts of a channel. rows is
-- [[{"text","url"}]], validated by the application.
create table post_buttons (
    instance_id text    not null default promo_current_instance(),
    chat_id     bigint  not null,
    enabled     boolean not null default true,
    rows        jsonb   not null default '[]' check (jsonb_typeof(rows) = 'array'),
    updated_at  timestamptz not null default now(),
    primary key (instance_id, chat_id),
    foreign key (instance_id, chat_id) references channels (instance_id, chat_id) on delete cascade
);

-- ── banners ───────────────────────────────────────────────────────────────
-- The content stays in the admin's chat with the bot (source_chat_id,
-- main_message_id) and is copied (no "forwarded from") at each send.
create table banners (
    instance_id     text    not null default promo_current_instance(),
    id              integer generated always as identity,
    name            text    not null check (char_length(name) between 1 and 64),
    source_chat_id  bigint  not null,
    main_message_id bigint  not null check (main_message_id > 0),
    keep_as_last    boolean not null default false,
    pin             boolean not null default false,
    delete_previous boolean not null default false,
    buttons         jsonb   not null default '[]' check (jsonb_typeof(buttons) = 'array'),
    version         bigint  not null default 1,
    created_by      bigint  not null default 0,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    primary key (instance_id, id)
);

create table banner_replies (
    instance_id      text    not null default promo_current_instance(),
    banner_id        integer not null,
    position         integer not null check (position >= 0),
    message_id       bigint  not null check (message_id > 0),
    duration_minutes integer not null check (duration_minutes between 1 and 10080),
    primary key (instance_id, banner_id, position),
    foreign key (instance_id, banner_id) references banners (instance_id, id) on delete cascade
);

-- ── campaigns ─────────────────────────────────────────────────────────────
-- windows is [{days, from, to}] in Tehran minutes (kit/schedule); empty means
-- all day. A cycle runs for the sum of its replies' durations, capped by
-- delete_after_minutes (0 = no cap) and by the end of the window.
create table campaigns (
    instance_id          text    not null default promo_current_instance(),
    id                   integer generated always as identity,
    name                 text    not null check (char_length(name) between 1 and 64),
    windows              jsonb   not null default '[]' check (jsonb_typeof(windows) = 'array'),
    interval_minutes     integer not null default 60 check (interval_minutes between 1 and 10080),
    order_mode           text    not null default 'rotate' check (order_mode in ('rotate', 'random')),
    rotation_minutes     integer not null default 0 check (rotation_minutes between 0 and 10080),
    delete_after_minutes integer not null default 0 check (delete_after_minutes between 0 and 10080),
    end_at               timestamptz,
    min_member_count     integer not null default 0 check (min_member_count >= 0),
    state                text    not null default 'draft' check (state in ('draft', 'running', 'paused', 'ended')),
    ended_reason         text    not null default '' check (ended_reason in ('', 'date', 'manual')),
    version              bigint  not null default 1,
    created_by           bigint  not null default 0,
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now(),
    primary key (instance_id, id),
    check ((state = 'ended') = (ended_reason <> ''))
);
create index campaigns_state on campaigns (instance_id, state);

create table campaign_banners (
    instance_id text    not null default promo_current_instance(),
    campaign_id integer not null,
    banner_id   integer not null,
    position    integer not null check (position >= 0),
    primary key (instance_id, campaign_id, banner_id),
    foreign key (instance_id, campaign_id) references campaigns (instance_id, id) on delete cascade,
    foreign key (instance_id, banner_id) references banners (instance_id, id) on delete cascade
);

create table campaign_targets (
    instance_id text    not null default promo_current_instance(),
    campaign_id integer not null,
    kind        text    not null check (kind in ('tag', 'channel')),
    tag_id      integer,
    chat_id     bigint,
    check ((kind = 'tag') = (tag_id is not null) and (kind = 'channel') = (chat_id is not null)),
    foreign key (instance_id, campaign_id) references campaigns (instance_id, id) on delete cascade,
    foreign key (instance_id, tag_id) references channel_tags (instance_id, id) on delete cascade,
    foreign key (instance_id, chat_id) references channels (instance_id, chat_id) on delete cascade
);
create unique index campaign_targets_tag on campaign_targets (instance_id, campaign_id, tag_id) where kind = 'tag';
create unique index campaign_targets_chat on campaign_targets (instance_id, campaign_id, chat_id) where kind = 'channel';

-- ── reservations: one send of one banner in one channel ──────────────────
-- end_at is when the cycle closes, next_at the earliest start of the next
-- cycle in the same channel. live_ids are the messages visible now (the main post and at most one
-- reply); posted_ids is every message this send ever made, so the keep-last
-- rule can tell the bot's own posts from other people's. The unique key is
-- what makes planning idempotent.
create table reservations (
    instance_id  text    not null default promo_current_instance(),
    id           bigint  generated always as identity,
    campaign_id  integer not null,
    banner_id    integer not null,
    chat_id      bigint  not null,
    scheduled_at timestamptz not null,
    end_at       timestamptz not null,
    next_at      timestamptz not null,
    state        text    not null default 'planned' check (state in ('planned', 'live', 'done', 'cut', 'cancelled', 'failed')),
    main_id      bigint  not null default 0,
    reply_index  integer not null default -1,
    live_ids     bigint[] not null default '{}',
    posted_ids   bigint[] not null default '{}',
    pinned_id    bigint  not null default 0,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, campaign_id, chat_id, scheduled_at),
    foreign key (instance_id, campaign_id) references campaigns (instance_id, id) on delete cascade,
    foreign key (instance_id, banner_id) references banners (instance_id, id) on delete cascade
);
create index reservations_chat on reservations (instance_id, chat_id, state);
create index reservations_open on reservations (instance_id, campaign_id) where state in ('planned', 'live');

-- ── jobs: the queue ───────────────────────────────────────────────────────
-- A worker claims a due job with FOR UPDATE SKIP LOCKED and a lease; a job
-- whose lease ran out is claimable again. idem_key is unique, so planning the
-- same step twice makes one job.
create table jobs (
    instance_id    text    not null default promo_current_instance(),
    id             bigint  generated always as identity,
    kind           text    not null check (kind in ('send', 'reply', 'delete', 'reminder', 'keep_last', 'end_cycle', 'buttons')),
    chat_id        bigint  not null,
    reservation_id bigint,
    arg            bigint  not null default 0,
    run_at         timestamptz not null,
    state          text    not null default 'pending' check (state in ('pending', 'running', 'done', 'failed', 'cancelled')),
    lease_until    timestamptz,
    attempts       integer not null default 0,
    last_error     text    not null default '' check (char_length(last_error) <= 200),
    idem_key       text    not null check (char_length(idem_key) between 1 and 96),
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, idem_key),
    foreign key (instance_id, reservation_id) references reservations (instance_id, id) on delete cascade
);
create index jobs_due on jobs (instance_id, run_at) where state in ('pending', 'running');
create index jobs_reservation on jobs (instance_id, reservation_id);
create index jobs_chat on jobs (instance_id, chat_id) where state in ('pending', 'running');

-- ── templates ─────────────────────────────────────────────────────────────
create table templates (
    instance_id text    not null default promo_current_instance(),
    id          integer generated always as identity,
    kind        text    not null check (kind in ('banner', 'campaign')),
    name        text    not null check (char_length(name) between 1 and 64),
    data        jsonb   not null default '{}' check (jsonb_typeof(data) = 'object'),
    created_by  bigint  not null default 0,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id)
);
create unique index templates_name on templates (instance_id, kind, lower(name));

-- ── RLS ───────────────────────────────────────────────────────────────────
do $$
declare t text;
begin
    foreach t in array array['channels','channel_tags','channel_tag_links','post_buttons','banners','banner_replies',
                             'campaigns','campaign_banners','campaign_targets','reservations','jobs','templates'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = promo_current_instance()) with check (instance_id = promo_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update, delete on channels, channel_tags, channel_tag_links, post_buttons, banners, banner_replies,
    campaigns, campaign_banners, campaign_targets, reservations, jobs, templates to promo_app;
