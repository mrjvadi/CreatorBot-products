-- 0011_storage_restore: restore and backup history are tenant-isolated.
-- Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into restore_runs (taken_from_instance, token_match, policy, codes_created, created_by)
values ('inst_other', false, 'skip', 3, 1);
insert into backup_runs (codes, items, bytes, created_by) values (3, 9, 1000, 1);

do $$ begin
    insert into restore_runs (token_match, policy, created_by) values (true, 'wipe', 1);
    raise exception 'an unknown policy was accepted';
exception when check_violation then null; end $$;

do $$ begin
    insert into restore_runs (token_match, policy, codes_created, created_by) values (true, 'skip', -1, 1);
    raise exception 'a negative count was accepted';
exception when check_violation then null; end $$;

-- A row cannot be written into another instance, whatever the column says.
do $$ begin
    insert into backup_runs (instance_id, created_by) values ('inst_B', 1);
    raise exception 'wrote a backup_runs row for another instance';
exception when insufficient_privilege then null; end $$;

select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from restore_runs;
    if n <> 0 then raise exception 'instance B saw % of A''s restore runs', n; end if;
    select count(*) into n from backup_runs;
    if n <> 0 then raise exception 'instance B saw % of A''s backup runs', n; end if;
    delete from restore_runs;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s restore runs', n; end if;
    update backup_runs set bytes = 0;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s backup runs', n; end if;
end $$;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from restore_runs;
delete from backup_runs;

\echo 'isolation 0011: ok'
