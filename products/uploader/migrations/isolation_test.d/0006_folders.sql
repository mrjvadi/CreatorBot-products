-- 0006_folders: folders are tenant-isolated, a parent must be this instance's
-- own folder (composite FK), and the database itself refuses a cycle and a
-- tree deeper than five levels. Run as the app role (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into folders (id, slug, title, parent_id, sort_order) values ('f6a1', 'f6a1', 'A1', null, 0);
insert into folders (id, slug, title, parent_id, sort_order) values ('f6a2', 'f6a2', 'A2', 'f6a1', 0);
insert into folders (id, slug, title, parent_id, sort_order) values ('f6a3', 'f6a3', 'A3', 'f6a2', 0);
insert into folders (id, slug, title, parent_id, sort_order) values ('f6a4', 'f6a4', 'A4', 'f6a3', 0);
insert into folders (id, slug, title, parent_id, sort_order) values ('f6a5', 'f6a5', 'A5', 'f6a4', 0);

-- the new columns have defaults
do $$
declare s int; u timestamptz;
begin
    select sort_order, updated_at into s, u from folders where id = 'f6a1';
    if s <> 0 or u is null then raise exception 'defaults changed'; end if;
end $$;

-- a sixth level is refused
do $$ begin
    insert into folders (id, slug, title, parent_id) values ('f6a6', 'f6a6', 'A6', 'f6a5');
    raise exception 'a sixth level was accepted';
exception when check_violation then null; end $$;

-- a folder cannot be its own parent, nor sit inside its own subtree
do $$ begin
    update folders set parent_id = 'f6a1' where id = 'f6a1';
    raise exception 'self parent was accepted';
exception when check_violation then null; end $$;
do $$ begin
    update folders set parent_id = 'f6a3' where id = 'f6a1';
    raise exception 'a cycle was accepted';
exception when check_violation then null; end $$;

-- moving a deep branch under a deep parent is refused, under the root is fine
insert into folders (id, slug, title, parent_id) values ('f6b1', 'f6b1', 'B1', null);
insert into folders (id, slug, title, parent_id) values ('f6b2', 'f6b2', 'B2', 'f6b1');
do $$ begin
    update folders set parent_id = 'f6b2' where id = 'f6a2';  -- 2 + 4 levels = 6
    raise exception 'a too deep move was accepted';
exception when check_violation then null; end $$;
update folders set parent_id = null where id = 'f6a2';

-- a code can sit in a folder; the FK keeps the folder alive while it does
insert into codes (id, slug, title, created_by, folder_id) values ('c6A', 'f6-code', 'In folder', 1001, 'f6b1');
do $$ begin
    delete from folders where id = 'f6b1';
    raise exception 'a folder with a subfolder was deleted';
exception when foreign_key_violation then null; end $$;

-- Instance B sees none of it, cannot attach to it, cannot change it.
select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from folders where id like 'f6%';
    if n <> 0 then raise exception 'instance B saw % of A''s folders', n; end if;
    update folders set title = 'hijacked' where id like 'f6%';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B renamed % of A''s folders', n; end if;
    delete from folders where id like 'f6%';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B deleted % of A''s folders', n; end if;
end $$;

-- B cannot hang a folder under A's folder, nor put a code in it
do $$ begin
    insert into folders (id, slug, title, parent_id) values ('f6x', 'f6x', 'X', 'f6a1');
    raise exception 'a folder under another instance''s folder was accepted';
exception when foreign_key_violation then null; end $$;
do $$ begin
    insert into codes (id, slug, title, created_by, folder_id) values ('c6B', 'f6-b', 'B', 1002, 'f6a1');
    raise exception 'a code in another instance''s folder was accepted';
exception when foreign_key_violation then null; end $$;

-- the same folder id and title are fine in B's own space
insert into folders (id, slug, title, parent_id) values ('f6a1', 'f6a1', 'B own', null);
delete from folders where id = 'f6a1';

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from codes where id = 'c6A';
delete from folders where id like 'f6%';

\echo 'isolation 0006: ok'
