-- 0007_delivery: preview chats are tenant-isolated and constrained.
-- Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into preview_chats (chat_id, title) values (-1001234, 'Preview A');

do $$ begin
    insert into preview_chats (chat_id, title) values (-1001234, 'duplicate');
    raise exception 'a duplicate preview chat was accepted';
exception when unique_violation then null; end $$;

do $$ begin
    insert into preview_chats (chat_id) values (0);
    raise exception 'chat id 0 was accepted';
exception when check_violation then null; end $$;

-- The same chat id is a different row for another instance.
select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from preview_chats;
    if n <> 0 then raise exception 'instance B saw % of A''s preview chats', n; end if;
    update preview_chats set title = 'hijack';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s preview chats', n; end if;
    delete from preview_chats;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s preview chats', n; end if;
end $$;

insert into preview_chats (chat_id, title) values (-1001234, 'Preview B');
delete from preview_chats;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from preview_chats;

\echo 'isolation 0007: ok'
