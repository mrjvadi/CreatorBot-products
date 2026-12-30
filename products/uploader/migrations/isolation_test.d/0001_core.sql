-- isolation_test.sql — proves that Row-Level Security actually isolates.
--
-- Run as the APP role, not the owner:
--
--   psql "postgres://uploader_test_app:app@localhost/uploader_test" \
--        -v ON_ERROR_STOP=1 -f migrations/isolation_test.sql
--
-- It must be the app role because the whole point is what a non-owner sees.
-- Run as the owner it would still pass (FORCE binds the owner too), but it
-- would not be proving the thing that matters.
--
-- Each block sets the instance, does something, and asserts. A failed assert
-- raises, and ON_ERROR_STOP turns that into a non-zero exit.

\set ON_ERROR_STOP on

-- ── a connection that has not identified itself sees nothing and can write nothing ──

select set_config('uploader.instance', '', false);

do $$
begin
    if (select count(*) from codes) <> 0 then
        raise exception 'an unidentified connection saw % codes', (select count(*) from codes);
    end if;
end $$;

do $$
begin
    insert into codes (id, slug, title, created_by) values ('leak', 'leak', 'leak', 1);
    raise exception 'an unidentified connection was allowed to insert';
exception
    when others then
        if sqlerrm like '%unidentified connection was allowed%' then raise; end if;
        -- refused, as it should be
end $$;

-- ── instance A writes ──

select set_config('uploader.instance', 'inst_A', false);

insert into admins (telegram_id, is_owner, manage_codes) values (1001, true, true);
insert into folders (id, slug, title) values ('fA', 'docs', 'Docs');
insert into codes (id, slug, title, folder_id, created_by)
    values ('cA1', 'alpha', 'Alpha file', 'fA', 1001),
           ('cA2', 'beta',  'Beta file',  null, 1001);
insert into code_items (code_id, position, kind, file_id, file_unique_id, token_fingerprint)
    values ('cA1', 0, 'document', 'BQACAgIAAxkBAAI', 'AgADAgAD', '0123456789abcdef');
insert into settings (key, value) values ('welcome', 'hello from A');
insert into users (telegram_id) values (5001), (5002);
insert into memberships (chat_id, telegram_id, member, joined_at) values (-100, 5001, true, now());
insert into broadcasts (text, created_by) values ('hello everyone', 1001);
insert into broadcast_messages (broadcast_id, telegram_id, message_id, delete_at)
    select id, 5001, 77, now() + interval '1 hour' from broadcasts;

-- The default filled instance_id from the setting; nobody typed it.
do $$
begin
    if (select count(*) from codes where instance_id = 'inst_A') <> 2 then
        raise exception 'instance_id was not defaulted from the session';
    end if;
end $$;

-- A cannot write a row claiming to be B, even by naming it.
do $$
begin
    insert into codes (instance_id, id, slug, title, created_by)
        values ('inst_B', 'forged', 'forged', 'forged', 1001);
    raise exception 'instance A was allowed to write a row for instance B';
exception
    when others then
        if sqlerrm like '%allowed to write a row for instance B%' then raise; end if;
end $$;

-- ── instance B sees none of it ──

select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from codes;
    if n <> 0 then raise exception 'instance B saw % of A''s codes', n; end if;
    select count(*) into n from code_items;
    if n <> 0 then raise exception 'instance B saw % of A''s items', n; end if;
    select count(*) into n from folders;
    if n <> 0 then raise exception 'instance B saw % of A''s folders', n; end if;
    select count(*) into n from admins;
    if n <> 0 then raise exception 'instance B saw % of A''s admins', n; end if;
    select count(*) into n from settings;
    if n <> 0 then raise exception 'instance B saw % of A''s settings', n; end if;
    select count(*) into n from users;
    if n <> 0 then raise exception 'instance B saw % of A''s users', n; end if;
    select count(*) into n from broadcasts;
    if n <> 0 then raise exception 'instance B saw % of A''s broadcasts', n; end if;
    select count(*) into n from broadcast_messages;
    if n <> 0 then raise exception 'instance B saw % of A''s broadcast messages', n; end if;
    select count(*) into n from memberships;
    if n <> 0 then raise exception 'instance B saw % of A''s memberships', n; end if;
end $$;

-- B cannot attach a broadcast message to A's broadcast: the composite foreign
-- key needs (instance_id, id), and B's instance_id never matches A's row.
do $$
begin
    insert into broadcast_messages (broadcast_id, telegram_id, message_id, delete_at)
        values (1, 5001, 78, now());
    raise exception 'instance B attached a message to A''s broadcast';
exception
    when foreign_key_violation then null; -- refused, as it should be
end $$;

-- B cannot reach A's rows by primary key either: the policy is on every
-- access path, not only on unfiltered scans.
do $$
begin
    if exists (select 1 from codes where id = 'cA1') then
        raise exception 'instance B read A''s code by id';
    end if;
end $$;

-- B cannot update or delete them: zero rows affected, no error.
do $$
declare n int;
begin
    update codes set title = 'hijacked' where id = 'cA1';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B updated % of A''s rows', n; end if;
    delete from codes where id = 'cA1';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s rows', n; end if;
end $$;

-- B can use the same slug: uniqueness is per instance.
insert into codes (id, slug, title, created_by) values ('cB1', 'alpha', 'B''s alpha', 2002);

-- ── back to A: everything is still there, untouched ──

select set_config('uploader.instance', 'inst_A', false);

do $$
declare n int; t text;
begin
    select count(*) into n from codes;
    if n <> 2 then raise exception 'instance A now has % codes', n; end if;
    select title into t from codes where id = 'cA1';
    if t <> 'Alpha file' then raise exception 'A''s code was changed to %', t; end if;
    if exists (select 1 from codes where id = 'cB1') then
        raise exception 'instance A saw B''s code';
    end if;
end $$;

-- ── the setting cannot be smuggled through a subquery or a function ──
--
-- Every policy calls uploader_current_instance(), which is STABLE and reads the
-- session setting. There is no per-row way to change it mid-statement.

do $$
declare n int;
begin
    select count(*) into n from codes
     where instance_id in ('inst_A', 'inst_B');
    if n <> 2 then raise exception 'naming other instances in a WHERE leaked % rows', n; end if;
end $$;

-- ── clean up so the file can run again ──

delete from codes;
delete from folders;
delete from admins;
delete from settings;
select set_config('uploader.instance', 'inst_B', false);
delete from codes;

\echo 'isolation: ok'
