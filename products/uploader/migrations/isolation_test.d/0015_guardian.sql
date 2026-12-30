-- 0015_guardian: guardian connections are tenant-isolated, and the CHECKs
-- refuse what must never be stored. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into guardian_links (guardian_username, key_id, key_plain) values ('guard_one_bot', 1, decode(repeat('ab', 32), 'hex'));
insert into guardian_links (guardian_username, key_id, key_sealed, mode, check_locks) values ('guard_two_bot', 65535, '\x0102', 'guardian_only', false);

-- exactly one of the two key columns; plain keys are 32 bytes; ids fit 16 bits
do $$ begin
    insert into guardian_links (guardian_username, key_id) values ('guard_none_bot', 1);
    raise exception 'a row with no key was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain, key_sealed) values ('guard_both_bot', 1, decode(repeat('ab', 32), 'hex'), '\x01');
    raise exception 'a row with two keys was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain) values ('guard_short_bot', 1, '\x01');
    raise exception 'a short plain key was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain) values ('guard_big_bot', 65536, decode(repeat('ab', 32), 'hex'));
    raise exception 'a key id over 16 bits was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain) values ('guard_one_bot', 2, decode(repeat('ab', 32), 'hex'));
    raise exception 'the same guardian twice was accepted';
exception when unique_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain, mode) values ('guard_mode_bot', 1, decode(repeat('ab', 32), 'hex'), 'strict');
    raise exception 'an unknown mode was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into guardian_links (guardian_username, key_id, key_plain) values ('Bad Name', 1, decode(repeat('ab', 32), 'hex'));
    raise exception 'a malformed username was accepted';
exception when check_violation then null; end $$;

-- Instance B sees none of it, cannot change it, and the same name is free there.
select set_config('uploader.instance', 'inst_B', false);
do $$
declare n int;
begin
    select count(*) into n from guardian_links;
    if n <> 0 then raise exception 'instance B saw % of A''s guardian links', n; end if;
    update guardian_links set mode = 'guardian_only';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed A''s guardian links'; end if;
    delete from guardian_links;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted A''s guardian links'; end if;
    begin
        insert into guardian_links (instance_id, guardian_username, key_id, key_plain) values ('inst_A', 'guard_evil_bot', 1, decode(repeat('ab', 32), 'hex'));
        raise exception 'instance B wrote a row for instance A';
    exception when insufficient_privilege then null; end;
end $$;
insert into guardian_links (guardian_username, key_id, key_plain) values ('guard_one_bot', 7, decode(repeat('cd', 32), 'hex'));

-- clean up so the file can run again
delete from guardian_links;
select set_config('uploader.instance', 'inst_A', false);
delete from guardian_links;

\echo 'isolation 0015: ok'
