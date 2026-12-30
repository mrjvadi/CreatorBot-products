-- 0008_locks: the lock library is tenant-isolated and its CHECKs refuse the
-- shapes the bot must never write. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into instance_locks (kind, mode, chat_id, title, url, member_cap)
    values ('chat', 'mandatory', -1008, 'A chan', 'https://t.me/a', 50);
insert into instance_locks (kind, mode, url, title) values ('link', 'optional', 'https://example.com/x', 'A link');
insert into lock_notifications (chat_id, telegram_id) values (-1008, 5);

-- a chat lock needs a chat id; a link lock must not have one
do $$ begin
    insert into instance_locks (kind, mode) values ('chat', 'mandatory');
    raise exception 'a chat lock without chat_id was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into instance_locks (kind, mode, chat_id, url) values ('link', 'optional', -5, 'https://x.y');
    raise exception 'a link lock with chat_id was accepted';
exception when check_violation then null; end $$;
-- a link can neither block nor be capped
do $$ begin
    insert into instance_locks (kind, mode, url) values ('link', 'mandatory', 'https://x.y');
    raise exception 'a mandatory link lock was accepted';
exception when check_violation then null; end $$;
do $$ begin
    update instance_locks set member_cap = 0 where chat_id = -1008;
    raise exception 'member_cap = 0 was accepted';
exception when check_violation then null; end $$;
do $$ begin
    update instance_locks set url = 'javascript:alert(1)' where chat_id = -1008;
    raise exception 'a non-https url was accepted';
exception when check_violation then null; end $$;
-- one library row per chat
do $$ begin
    insert into instance_locks (kind, mode, chat_id) values ('chat', 'optional', -1008);
    raise exception 'a second lock for the same chat was accepted';
exception when unique_violation then null; end $$;

-- Instance B sees none of it and cannot change it, and may reuse the chat.
select set_config('uploader.instance', 'inst_B', false);
do $$
declare n int;
begin
    select count(*) into n from instance_locks;
    if n <> 0 then raise exception 'instance B saw % of A''s locks', n; end if;
    select count(*) into n from lock_notifications;
    if n <> 0 then raise exception 'instance B saw A''s notices'; end if;
    update instance_locks set active = false;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s locks', n; end if;
    delete from instance_locks;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s locks', n; end if;
    insert into instance_locks (kind, mode, chat_id) values ('chat', 'optional', -1008);
end $$;
delete from instance_locks;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from instance_locks;
delete from lock_notifications;

\echo 'isolation 0008: ok'
