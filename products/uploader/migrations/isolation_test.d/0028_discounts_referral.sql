-- 0028_discounts_referral: codes, uses, selections, tries and rewards are
-- tenant-isolated. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);
insert into discount_codes (code, percent) values ('ISO', 10);
insert into discount_selections (user_id, target, code_id) select 7, 'p:1', id from discount_codes where code = 'ISO';
insert into code_tries (user_id, at) values (7, now());

select set_config('uploader.instance', 'inst_B', false);
do $$ declare n int; begin
    select (select count(*) from discount_codes) + (select count(*) from discount_selections)
         + (select count(*) from code_tries) + (select count(*) from discount_uses)
         + (select count(*) from referral_rewards) into n;
    if n <> 0 then raise exception 'instance B saw A''s growth rows'; end if;
    delete from discount_codes;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted A''s code'; end if;
end $$;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from discount_selections;
delete from code_tries;
delete from discount_codes;

\echo 'isolation 0028: ok'
