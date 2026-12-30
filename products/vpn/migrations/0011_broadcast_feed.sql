-- 0011_broadcast_feed.sql — broadcasts move to kit's Feed (drafts, copy,
-- forward, pin, pause, auto-delete, delete-sent). Expand-only.
--
-- The Feed lives in "posts". "broadcasts" and "broadcast_recipients" stay as
-- the previous release wrote them: every one of its broadcasts is mirrored
-- into posts, with its frozen list of people still to be reached, and the
-- triggers below keep the two in step, so that nobody gets a message twice
-- across the upgrade, a rollback and a second upgrade. Broadcasts made by the
-- new release live only in posts: the previous release neither shows nor
-- sends them.

create table posts (
    instance_id         text    not null default vpn_current_instance(),
    id                  bigint  generated always as identity,
    client_key          text    check (char_length(client_key) between 1 and 64),
    audience            text    not null default 'all' check (audience in ('all', 'active', 'expired', 'never')),
    kind                text    not null default 'text',
    text                text    not null default '',
    button_title        text    not null default '',
    button_url          text    not null default '',
    auto_delete_after_s integer not null default 0,
    pin                 boolean not null default false,
    parse_html          boolean not null default false,
    src_chat_id         bigint,
    src_message_id      bigint,
    code_id             text,
    status              text    not null default 'queued'
        check (status in ('awaiting', 'ready', 'queued', 'running', 'done', 'cancelled', 'failed')),
    paused_at           timestamptz,
    created_by          bigint  not null,
    created_at          timestamptz not null default now(),
    started_at          timestamptz,
    finished_at         timestamptz,
    total               integer not null default 0,
    sent                integer not null default 0,
    failed              integer not null default 0,
    blocked             integer not null default 0,
    unknown             integer not null default 0,
    cursor              bigint  not null default 0,
    in_flight           bigint,
    delete_requested_at timestamptz,
    limited_until       timestamptz,
    last_error          text    not null default '',
    notify_chat         bigint,
    notify_message      bigint,
    legacy_id           bigint, -- the row of "broadcasts" this one mirrors
    primary key (instance_id, id),
    unique (instance_id, client_key),
    unique (instance_id, legacy_id)
);
create index posts_open on posts (instance_id, id) where status in ('queued', 'running');

create table broadcast_messages (
    instance_id  text   not null default vpn_current_instance(),
    broadcast_id bigint not null,
    telegram_id  bigint not null,
    message_id   bigint not null,
    sent_at      timestamptz not null default now(),
    delete_at    timestamptz,
    deleted_at   timestamptz,
    primary key (instance_id, broadcast_id, telegram_id, message_id),
    foreign key (instance_id, broadcast_id) references posts (instance_id, id) on delete cascade
);
create index broadcast_messages_due on broadcast_messages (instance_id, delete_at) where deleted_at is null;

do $$
declare t text;
begin
    foreach t in array array['posts', 'broadcast_messages'] loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format('create policy %I on %I using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance())', t || '_tenant', t);
    end loop;
end $$;

grant select, insert, update on posts, broadcast_messages to vpn_app;

-- The previous release made or moved a broadcast: show the same in posts.
create function vpn_broadcast_to_post() returns trigger language plpgsql as $$
begin
    insert into posts as p (instance_id, legacy_id, client_key, audience, text, button_title, button_url, status,
                            paused_at, created_by, created_at, started_at, finished_at, limited_until, last_error)
    values (new.instance_id, new.id, new.client_key, new.audience, new.body, new.button_title, new.button_url,
            case new.status when 'paused' then 'ready' else new.status end,
            case new.status when 'paused' then now() end,
            new.created_by, new.created_at, new.created_at, new.finished_at, new.wait_until, new.reason)
    on conflict (instance_id, legacy_id) do update set
        status = excluded.status, paused_at = excluded.paused_at, finished_at = excluded.finished_at,
        limited_until = excluded.limited_until, last_error = excluded.last_error;
    return null;
end $$;

create trigger broadcasts_to_posts after insert or update on broadcasts
    for each row when (pg_trigger_depth() = 0) execute function vpn_broadcast_to_post();

create function vpn_recipients_added() returns trigger language plpgsql as $$
begin
    update posts p set total = p.total + a.n
      from (select instance_id, broadcast_id, count(*) n from added group by 1, 2) a
     where p.instance_id = a.instance_id and p.legacy_id = a.broadcast_id;
    return null;
end $$;

create trigger recipients_added after insert on broadcast_recipients referencing new table as added
    for each statement execute function vpn_recipients_added();

create function vpn_recipient_moved() returns trigger language plpgsql as $$
begin
    update posts set
        sent    = sent    + (new.state = 'sent')::int    - (old.state = 'sent')::int,
        failed  = failed  + (new.state = 'failed')::int  - (old.state = 'failed')::int,
        blocked = blocked + (new.state = 'blocked')::int - (old.state = 'blocked')::int,
        unknown = unknown + (new.state = 'unknown')::int - (old.state = 'unknown')::int
     where instance_id = new.instance_id and legacy_id = new.broadcast_id;
    return null;
end $$;

create trigger recipients_moved after update of state on broadcast_recipients
    for each row when (pg_trigger_depth() = 0 and old.state is distinct from new.state)
    execute function vpn_recipient_moved();

-- The new release moved a mirrored broadcast: keep the old rows in step, so
-- that a rolled-back release goes on exactly where this one stopped.
create function vpn_post_to_broadcast() returns trigger language plpgsql as $$
declare
    becomes text;
begin
    if new.in_flight is distinct from old.in_flight then
        if new.in_flight is not null then
            update broadcast_recipients set state = 'sending'
             where instance_id = new.instance_id and broadcast_id = new.legacy_id
               and telegram_id = new.in_flight and state = 'pending';
            -- taken meanwhile by a process of the previous release
            if not found then
                raise exception 'vpn: recipient already taken' using errcode = 'serialization_failure';
            end if;
        else
            becomes := case
                when new.cursor < old.in_flight then 'pending'
                when new.sent > old.sent then 'sent'
                when new.blocked > old.blocked then 'blocked'
                when new.unknown > old.unknown then 'unknown'
                else 'failed' end;
            update broadcast_recipients set state = becomes
             where instance_id = new.instance_id and broadcast_id = new.legacy_id and telegram_id = old.in_flight;
        end if;
    end if;
    if new.status is distinct from old.status or new.paused_at is distinct from old.paused_at
       or new.limited_until is distinct from old.limited_until then
        update broadcasts set
            status = case when new.status in ('queued', 'running') then 'running'
                          when new.status = 'ready' then 'paused'
                          when new.status = 'done' then 'done' else 'cancelled' end,
            reason = new.last_error, wait_until = new.limited_until, finished_at = new.finished_at
         where instance_id = new.instance_id and id = new.legacy_id;
    end if;
    return null;
end $$;

create trigger posts_to_broadcasts after update on posts
    for each row when (new.legacy_id is not null and pg_trigger_depth() = 0)
    execute function vpn_post_to_broadcast();

-- What is already there. The owner must see every bot's rows for this, so row
-- security is not forced on it while the rows are copied.
alter table broadcasts no force row level security;
alter table broadcast_recipients no force row level security;
alter table posts no force row level security;

insert into posts (instance_id, legacy_id, client_key, audience, text, button_title, button_url, status, paused_at,
                   created_by, created_at, started_at, finished_at, limited_until, last_error,
                   total, sent, failed, blocked, unknown)
select b.instance_id, b.id, b.client_key, b.audience, b.body, b.button_title, b.button_url,
       case b.status when 'paused' then 'ready' else b.status end,
       case b.status when 'paused' then now() end,
       b.created_by, b.created_at, b.created_at, b.finished_at, b.wait_until, b.reason,
       c.total, c.sent, c.failed, c.blocked, c.unknown
  from broadcasts b
 cross join lateral (
    select count(*) total,
           count(*) filter (where r.state = 'sent') sent,
           count(*) filter (where r.state = 'failed') failed,
           count(*) filter (where r.state = 'blocked') blocked,
           count(*) filter (where r.state in ('unknown', 'sending')) unknown
      from broadcast_recipients r
     where r.instance_id = b.instance_id and r.broadcast_id = b.id) c
 order by b.instance_id, b.id;

alter table broadcasts force row level security;
alter table broadcast_recipients force row level security;
alter table posts force row level security;
