-- 0020_payment_receipts: payment_messages is tenant-isolated and a receipt
-- photo cannot credit twice. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);
insert into sub_plans (title, price_minor, currency, duration_days, lifetime) values ('Forever', 50000, 'IRT', 3650, true);
insert into payments (telegram_id, plan_id, method, currency, amount_minor, external_ref, receipt_file_id, receipt_kind)
    select 7, id, 'card', 'IRT', 50000, 'photo:UNIQ1', 'FILE1', 'photo' from sub_plans where title = 'Forever';
insert into payment_messages (payment_id, chat_id, message_id, role)
    select id, 7, 100, 'user' from payments where external_ref = 'photo:UNIQ1';

-- the same photo twice is refused while the first is live
do $$ begin
    insert into payments (telegram_id, plan_id, method, currency, amount_minor, external_ref)
        select 8, id, 'card', 'IRT', 1, 'photo:UNIQ1' from sub_plans limit 1;
    raise exception 'the same receipt photo was accepted twice';
exception when unique_violation then null; end $$;
-- an unknown role / receipt kind is refused
do $$ begin
    insert into payment_messages (payment_id, chat_id, message_id, role)
        select id, 7, 101, 'robot' from payments limit 1;
    raise exception 'an unknown role was accepted';
exception when check_violation then null; end $$;
do $$ begin
    update payments set receipt_kind = 'video';
    raise exception 'an unknown receipt kind was accepted';
exception when check_violation then null; end $$;

select set_config('uploader.instance', 'inst_B', false);
do $$ declare n int; begin
    select count(*) into n from payment_messages;
    if n <> 0 then raise exception 'instance B saw A''s payment messages'; end if;
    delete from payment_messages;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted A''s payment messages'; end if;
end $$;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from payments;
delete from sub_plans;

\echo 'isolation 0020: ok'
