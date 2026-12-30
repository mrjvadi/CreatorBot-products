-- 0005_code_options: the shared columns are tenant-isolated like the tables
-- they sit on, and their CHECKs refuse the states the lanes must never write.
-- Run as the app role, like every file in this directory (see run_isolation.sh).

\set ON_ERROR_STOP on

select set_config('uploader.instance', 'inst_A', false);

insert into codes (id, slug, title, created_by, protect_content, max_total_deliveries, sort_order)
    values ('o5A', 'opts-a', 'Opts A', 1001, true, 100, 7);
insert into code_items (code_id, position, kind, file_id, file_unique_id, token_fingerprint,
                        caption_entities, cover_file_id, cover_unique_id, cover_token_fingerprint,
                        storage_chat_id, storage_message_id, caption_above)
    values ('o5A', 0, 'video', 'F', 'U', '0123456789abcdef',
            '[{"type":"bold","offset":0,"length":2}]', 'CF', 'CU', '0123456789abcdef', -1001, 55, true);

-- Old-shaped rows stay valid: defaults apply.
insert into codes (id, slug, title, created_by) values ('o5Plain', 'opts-plain', 'Plain', 1001);
do $$
declare p boolean; m int; s int;
begin
    select protect_content, max_total_deliveries, sort_order into p, m, s from codes where id = 'o5Plain';
    if p or m is not null or s <> 0 then raise exception 'defaults changed: % % %', p, m, s; end if;
end $$;

-- CHECKs.
do $$ begin
    update codes set max_total_deliveries = 0 where id = 'o5A';
    raise exception 'max_total_deliveries = 0 was accepted';
exception when check_violation then null; end $$;

do $$ begin
    update code_items set cover_token_fingerprint = null where code_id = 'o5A';
    raise exception 'a cover without its token fingerprint was accepted';
exception when check_violation then null; end $$;

do $$ begin
    update code_items set storage_message_id = null where code_id = 'o5A';
    raise exception 'a half storage reference was accepted';
exception when check_violation then null; end $$;

do $$ begin
    update code_items set caption_entities = '{}' where code_id = 'o5A';
    raise exception 'non-array caption_entities was accepted';
exception when check_violation then null; end $$;

-- Instance B sees none of it and cannot change it.
select set_config('uploader.instance', 'inst_B', false);

do $$
declare n int;
begin
    select count(*) into n from codes where id in ('o5A', 'o5Plain');
    if n <> 0 then raise exception 'instance B saw % of A''s option rows', n; end if;
    select count(*) into n from code_items where code_id = 'o5A';
    if n <> 0 then raise exception 'instance B saw A''s item options'; end if;
    update code_items set storage_chat_id = 1, storage_message_id = 1 where code_id = 'o5A';
    get diagnostics n = row_count;
    if n <> 0 then raise exception 'instance B changed % of A''s items', n; end if;
end $$;

-- clean up so the file can run again
select set_config('uploader.instance', 'inst_A', false);
delete from codes where id in ('o5A', 'o5Plain');

\echo 'isolation 0005: ok'
