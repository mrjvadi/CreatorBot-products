-- 0010_broadcast_v2: kinds carry what they need, a code's deletion cancels its
-- open broadcasts, and another instance sees and changes none of it.
-- Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into codes (id, slug, title, created_by) values ('e10c', 'bc-code', 'Broadcast code', 1001);

insert into broadcasts (id, text, created_by) overriding system value values (910, 'plain', 1001);
insert into broadcasts (id, kind, text, src_chat_id, src_message_id, pin, created_by) overriding system value
    values (911, 'copy', 'a preview', 1001, 77, true, 1001);
insert into broadcasts (id, kind, text, code_id, created_by) overriding system value
    values (912, 'code', '', 'e10c', 1001);
insert into broadcasts (id, kind, text, status, created_by) overriding system value
    values (913, 'forward', '', 'awaiting', 1001);
insert into broadcast_messages (broadcast_id, telegram_id, message_id, delete_at) values (910, 5, 1, null);
insert into broadcast_messages (broadcast_id, telegram_id, message_id, delete_at) values (910, 5, 2, now());

-- The shape CHECKs.
do $$ begin
    insert into broadcasts (kind, text, created_by) values ('copy', '', 1001);
    raise exception 'a copy without a source was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (kind, text, created_by) values ('code', '', 1001);
    raise exception 'a code broadcast without a code was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (kind, text, src_chat_id, src_message_id, created_by) values ('text', 'x', 1, 2, 1001);
    raise exception 'a text broadcast with a source was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (kind, text, created_by) values ('text', '', 1001);
    raise exception 'an empty text broadcast was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (kind, text, created_by) values ('album', 'x', 1001);
    raise exception 'an unknown kind was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (text, status, created_by) values ('x', 'paused', 1001);
    raise exception 'an unknown status was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into broadcasts (kind, text, code_id, created_by) values ('code', '', 'nope', 1001);
    raise exception 'a code broadcast for a missing code was accepted';
exception when foreign_key_violation then null; end $$;

-- A message may be recorded more than once per user (a code sends several),
-- but not the same message twice.
do $$ begin
    insert into broadcast_messages (broadcast_id, telegram_id, message_id, delete_at) values (910, 5, 2, now());
    raise exception 'the same message was recorded twice';
exception when unique_violation then null; end $$;

-- Deleting the code cancels the open broadcast for it and keeps the row.
do $$
declare s text; c text;
begin
    delete from codes where id = 'e10c';
    select status, code_id into s, c from broadcasts where id = 912;
    if s <> 'cancelled' or c is not null then
        raise exception 'code deletion left the broadcast % / %', s, c;
    end if;
end $$;

-- Instance B sees none of it and cannot change it.
select set_config('uploader.instance', 'inst_B', false);
do $$
declare n int;
begin
    select count(*) into n from broadcasts where id between 910 and 913;
    if n <> 0 then raise exception 'instance B saw % of A''s broadcasts', n; end if;
    select count(*) into n from broadcast_messages where broadcast_id = 910;
    if n <> 0 then raise exception 'instance B saw A''s broadcast messages'; end if;
    update broadcasts set pin = true where id = 911;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s broadcasts', n; end if;
    -- B cannot point a broadcast at A's code (composite FK).
    begin
        insert into broadcasts (kind, text, code_id, created_by) values ('code', '', 'e10c', 1);
        raise exception 'instance B referenced A''s code';
    exception when foreign_key_violation then null; end;
end $$;

-- Clean up as A.
select set_config('uploader.instance', 'inst_A', false);
delete from broadcasts where id between 910 and 913;
