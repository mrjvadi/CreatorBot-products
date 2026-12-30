-- 0013_payments: plans, payments, subscriptions and gateway secrets are
-- tenant-isolated, and their CHECKs / unique index refuse what must never be
-- written. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into sub_plans (title, price_minor, currency, duration_days) values ('Monthly', 50000, 'IRT', 30);
insert into payments (telegram_id, plan_id, method, currency, amount_minor, external_ref)
    select 7, id, 'zarinpal', 'IRT', 50000, 'A0001' from sub_plans where title = 'Monthly';
insert into subscriptions (telegram_id, plan_id, expires_at)
    select 7, id, now() + interval '30 days' from sub_plans where title = 'Monthly';
insert into gateway_secrets (method, ciphertext) values ('zarinpal', '\x0102');

-- a plan needs a positive price, a known currency and a duration
do $$ begin
    insert into sub_plans (title, price_minor, currency, duration_days) values ('x', 0, 'IRT', 30);
    raise exception 'a free plan was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into sub_plans (title, price_minor, currency, duration_days) values ('x', 5, 'USD', 30);
    raise exception 'an unknown currency was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into sub_plans (title, price_minor, currency, duration_days) values ('x', 5, 'IRT', 0);
    raise exception 'a zero-day plan was accepted';
exception when check_violation then null; end $$;

-- a payment: known method and status; the same reference cannot credit twice
do $$ begin
    insert into payments (telegram_id, plan_id, method, currency, amount_minor)
        select 7, id, 'paypal', 'IRT', 1 from sub_plans limit 1;
    raise exception 'an unknown method was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into payments (telegram_id, plan_id, method, currency, amount_minor, status)
        select 7, id, 'card', 'IRT', 1, 'done' from sub_plans limit 1;
    raise exception 'an unknown status was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into payments (telegram_id, plan_id, method, currency, amount_minor, external_ref)
        select 8, id, 'zarinpal', 'IRT', 50000, 'A0001' from sub_plans limit 1;
    raise exception 'a repeated (method, external_ref) was accepted';
exception when unique_violation then null; end $$;
-- ... but an empty reference is not a reference, and a rejected one is freed
insert into payments (telegram_id, plan_id, method, currency, amount_minor)
    select 8, id, 'card', 'IRT', 1 from sub_plans limit 1;
insert into payments (telegram_id, plan_id, method, currency, amount_minor)
    select 9, id, 'card', 'IRT', 1 from sub_plans limit 1;
update payments set status = 'rejected' where external_ref = 'A0001';
insert into payments (telegram_id, plan_id, method, currency, amount_minor, external_ref)
    select 8, id, 'zarinpal', 'IRT', 50000, 'A0001' from sub_plans limit 1;

-- a plan that payments refer to cannot be deleted
do $$ begin
    delete from sub_plans;
    raise exception 'a plan with payments was deleted';
exception when foreign_key_violation then null; end $$;

-- Instance B sees none of it, cannot change it, and cannot point at A's plan.
select set_config('uploader.instance', 'inst_B', false);
do $$
declare n int; pid bigint;
begin
    select count(*) into n from sub_plans;
    if n <> 0 then raise exception 'instance B saw % of A''s plans', n; end if;
    select count(*) into n from payments;
    if n <> 0 then raise exception 'instance B saw A''s payments'; end if;
    select count(*) into n from subscriptions;
    if n <> 0 then raise exception 'instance B saw A''s subscriptions'; end if;
    select count(*) into n from gateway_secrets;
    if n <> 0 then raise exception 'instance B saw A''s gateway secrets'; end if;
    update payments set status = 'confirmed';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s payments', n; end if;
    delete from gateway_secrets;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted A''s secrets'; end if;
end $$;
-- B cannot write a payment for A's plan (the composite FK needs B's own plan)
do $$ declare pid bigint; begin
    select id into pid from sub_plans;
    if pid is not null then raise exception 'B sees a plan'; end if;
    begin
        insert into payments (telegram_id, plan_id, method, currency, amount_minor) values (1, 1, 'card', 'IRT', 1);
        raise exception 'B referenced A''s plan';
    exception when foreign_key_violation then null; end;
end $$;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from payments;
delete from subscriptions;
delete from gateway_secrets;
delete from sub_plans;
select set_config('uploader.instance', 'inst_B', false);
delete from payments;

\echo 'isolation 0013: ok'
