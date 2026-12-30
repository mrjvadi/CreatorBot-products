-- 0027_intake: import jobs, their posts and the grouping batches are
-- tenant-isolated. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);
insert into import_jobs (user_id, source_ref, first_id, last_id, next_id, mode) values (7, '@a_channel', 1, 5, 1, 'each');
insert into import_posts (job_id, message_id, outcome) select id, 1, 'skipped' from import_jobs;
insert into intake_batches (user_id, due_at) values (7, now());
insert into intake_files (batch_id, user_id, message_id, message) select id, 7, 11, '{}' from intake_batches;

-- one running job per instance
do $$ begin
    insert into import_jobs (user_id, source_ref, first_id, last_id, next_id, mode) values (8, '@b_channel', 1, 5, 1, 'one');
    raise exception 'a second running import was accepted';
exception when unique_violation then null; end $$;

select set_config('uploader.instance', 'inst_B', false);
do $$ declare n int; begin
    select (select count(*) from import_jobs) + (select count(*) from import_posts)
         + (select count(*) from intake_batches) + (select count(*) from intake_files) into n;
    if n <> 0 then raise exception 'instance B saw A''s intake rows'; end if;
    update import_jobs set state = 'cancelled';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B cancelled A''s import'; end if;
    delete from intake_batches;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted A''s batch'; end if;
end $$;
-- B's own running job does not collide with A's
insert into import_jobs (user_id, source_ref, first_id, last_id, next_id, mode) values (9, '@c_channel', 1, 5, 1, 'one');
delete from import_jobs;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from import_jobs;
delete from intake_batches;

\echo 'isolation 0027: ok'
