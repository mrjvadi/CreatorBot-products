-- 0012_uploads: the approval queue, quota and bans are tenant-isolated, and the
-- table's own rules hold. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into upload_requests (telegram_id, kind, file_id, file_unique_id, token_fingerprint, file_size)
values (7, 'document', 'FID', 'UNI', '0123456789abcdef', 1000);
insert into upload_quota (telegram_id, day, count) values (7, '2026-01-01', 1);
insert into upload_bans (telegram_id, banned_by) values (7, 1);

-- The same person's second copy of a file that still waits is refused ...
do $$ begin
    insert into upload_requests (telegram_id, kind, file_id, file_unique_id, token_fingerprint, file_size)
    values (7, 'document', 'FID2', 'UNI', '0123456789abcdef', 1000);
    raise exception 'a second pending copy was accepted';
exception when unique_violation then null; end $$;

-- ... and a rejected one frees the slot, but must have lost its file_id.
do $$ begin
    update upload_requests set status = 'rejected', decided_by = 1, decided_at = now();
    raise exception 'a rejection kept the file_id';
exception when check_violation then null; end $$;
update upload_requests set status = 'rejected', file_id = '', decided_by = 1, decided_at = now();
insert into upload_requests (telegram_id, kind, file_id, file_unique_id, token_fingerprint, file_size)
values (7, 'document', 'FID3', 'UNI', '0123456789abcdef', 1000);

-- An approval without a code is refused by the schema.
do $$ begin
    update upload_requests set status = 'approved', decided_by = 1, decided_at = now() where file_id = 'FID3';
    raise exception 'an approval without a code was accepted';
exception when check_violation then null; end $$;

-- An unknown size is not a row.
do $$ begin
    insert into upload_requests (telegram_id, kind, file_id, file_unique_id, token_fingerprint, file_size)
    values (8, 'document', 'X', 'Y', '0123456789abcdef', 0);
    raise exception 'a request of unknown size was accepted';
exception when check_violation then null; end $$;

-- A row cannot be written into another instance, whatever the column says.
do $$ begin
    insert into upload_bans (instance_id, telegram_id, banned_by) values ('inst_B', 9, 1);
    raise exception 'wrote an upload_bans row for another instance';
exception when insufficient_privilege then null; end $$;

select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from upload_requests;
    if n <> 0 then raise exception 'instance B saw % of A''s upload requests', n; end if;
    select count(*) into n from upload_quota;
    if n <> 0 then raise exception 'instance B saw % of A''s quota rows', n; end if;
    select count(*) into n from upload_bans;
    if n <> 0 then raise exception 'instance B saw % of A''s upload bans', n; end if;
    delete from upload_requests;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s requests', n; end if;
    update upload_quota set count = 0;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s quota rows', n; end if;
    delete from upload_bans;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s bans', n; end if;
end $$;

-- B's own rows are independent of A's: the same person and file are fine here.
insert into upload_requests (telegram_id, kind, file_id, file_unique_id, token_fingerprint, file_size)
values (7, 'document', 'FID', 'UNI', '0123456789abcdef', 1000);
delete from upload_requests;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from upload_requests;
delete from upload_quota;
delete from upload_bans;

\echo 'isolation 0012: ok'
