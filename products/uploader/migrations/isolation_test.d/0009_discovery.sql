-- 0009_discovery: votes, reports and the audit log are tenant-isolated, their
-- CHECKs refuse the shapes the bot must never write, and the audit log is
-- append-only for the app role. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

-- The audit log cannot be cleaned up by the app role (that is the point), so
-- this file uses a fresh action name per run and asserts only on its own rows.
insert into codes (id, slug, title, created_by) values ('d9A', 'disc-a', 'Disc A', 1001);
insert into code_votes (code_id, telegram_id, value) values ('d9A', 5, 1), ('d9A', 6, -1);
insert into reports (code_id, code_slug, reporter) values ('d9A', 'disc-a', 5);
insert into audit_log (actor, action, target) values (1001, 'iso.0009', 'disc-a');

-- votes: +1 or -1 only, one per person per code
do $$ begin
    insert into code_votes (code_id, telegram_id, value) values ('d9A', 7, 0);
    raise exception 'a zero vote was accepted';
exception when check_violation then null; end $$;
do $$ begin
    insert into code_votes (code_id, telegram_id, value) values ('d9A', 5, -1);
    raise exception 'a second vote by the same person was accepted';
exception when unique_violation then null; end $$;
do $$ begin
    insert into code_votes (code_id, telegram_id, value) values ('no-such-code', 5, 1);
    raise exception 'a vote on a code that does not exist was accepted';
exception when foreign_key_violation then null; end $$;

-- reports: one open report per person per code; a handled one needs an action
do $$ begin
    insert into reports (code_id, code_slug, reporter) values ('d9A', 'disc-a', 5);
    raise exception 'a second open report was accepted';
exception when unique_violation then null; end $$;
do $$ begin
    update reports set handled_by = 1001, handled_at = now() where reporter = 5;
    raise exception 'a handled report with no action was accepted';
exception when check_violation then null; end $$;
update reports set handled_by = 1001, handled_at = now(), action = 'dismissed' where reporter = 5;
-- once handled, the same person may report again
insert into reports (code_id, code_slug, reporter) values ('d9A', 'disc-a', 5);
do $$ begin
    update reports set action = 'banned_everyone' where reporter = 5;
    raise exception 'an unknown report action was accepted';
exception when check_violation then null; end $$;

-- the audit log is append-only for the app role
do $$ begin
    update audit_log set action = 'rewritten';
    raise exception 'the app role updated the audit log';
exception when insufficient_privilege then null; end $$;
do $$ begin
    delete from audit_log;
    raise exception 'the app role deleted from the audit log';
exception when insufficient_privilege then null; end $$;

-- deliveries.counted defaults to true
insert into deliveries (code_id, telegram_id) values ('d9A', 5);
do $$
declare c boolean;
begin
    select counted into c from deliveries where code_id = 'd9A';
    if not c then raise exception 'deliveries.counted must default to true'; end if;
end $$;

-- Instance B sees none of it and cannot change it.
select set_config('uploader.instance', 'inst_B', false);
do $$
declare n int;
begin
    select count(*) into n from code_votes;
    if n <> 0 then raise exception 'instance B saw % of A''s votes', n; end if;
    select count(*) into n from reports;
    if n <> 0 then raise exception 'instance B saw % of A''s reports', n; end if;
    select count(*) into n from audit_log;
    if n <> 0 then raise exception 'instance B saw % of A''s audit rows', n; end if;
    update reports set note = 'x';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s reports', n; end if;
    delete from code_votes;
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s votes', n; end if;
end $$;
do $$ begin
    insert into audit_log (instance_id, actor, action) values ('inst_A', 1, 'forged');
    raise exception 'instance B wrote an audit row for A';
exception when insufficient_privilege or check_violation then null; end $$;

-- clean up (everything but the append-only audit row)
select set_config('uploader.instance', 'inst_A', false);
delete from code_votes;
delete from reports;
delete from deliveries where code_id = 'd9A';
delete from codes where id = 'd9A';

\echo 'isolation 0009: ok'
