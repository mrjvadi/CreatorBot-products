-- 0006: folders (Lane F of PARITY.md).
--
-- The folders table and its RLS exist since 0001; this adds what a folder tree
-- needs: a manual order among siblings, an update time, an index for listing
-- children in order, and the tree rule enforced by the database itself, so a
-- bug in the bot or the panel cannot write a cycle or a tree deeper than five
-- levels. No new table, so no new policy: the tenant policy and grants of
-- 0001 already cover `folders`.

begin;

alter table folders
    add column sort_order int not null default 0,
    add column updated_at timestamptz not null default now();

-- Children of one parent, in display order. The root level is parent_id null.
create index folders_children on folders (instance_id, parent_id, sort_order, created_at);

-- Codes of one folder (the folder page and the user's browsing).
create index codes_folder on codes (instance_id, folder_id) where folder_id is not null;

-- The tree rule: a folder is not its own ancestor, and no branch is deeper
-- than five levels (the root level is level 1). internal/code/folder.go
-- checks the same thing first, so a person gets a sentence; this is the
-- backstop. check_violation (23514) is what the store maps to ErrInvalid.
create function folders_check_tree() returns trigger
language plpgsql as $$
declare
    up_depth   int;
    is_cycle   boolean;
    down_depth int;
begin
    if new.parent_id is null then
        -- a root folder: only its own subtree could be too deep, and moving
        -- a folder to the root makes the tree shallower, never deeper.
        return new;
    end if;
    if new.parent_id = new.id then
        raise exception 'a folder cannot be inside itself' using errcode = '23514';
    end if;

    -- the new parent and all of its ancestors, with how many levels up
    with recursive up as (
        select id, parent_id, 1 as d from folders
         where instance_id = new.instance_id and id = new.parent_id
        union all
        select f.id, f.parent_id, up.d + 1 from folders f
          join up on f.instance_id = new.instance_id and f.id = up.parent_id
         where up.d < 64
    )
    select max(d), coalesce(bool_or(id = new.id), false) into up_depth, is_cycle from up;

    if is_cycle then
        raise exception 'a folder cannot be moved inside its own subfolder' using errcode = '23514';
    end if;

    -- how many levels of subfolders hang below this folder
    with recursive down as (
        select id, 1 as d from folders
         where instance_id = new.instance_id and parent_id = new.id
        union all
        select f.id, down.d + 1 from folders f
          join down on f.instance_id = new.instance_id and f.parent_id = down.id
         where down.d < 64
    )
    select coalesce(max(d), 0) into down_depth from down;

    if coalesce(up_depth, 0) + 1 + down_depth > 5 then
        raise exception 'folders can be at most 5 levels deep' using errcode = '23514';
    end if;
    return new;
end $$;

create trigger folders_tree
    before insert or update of parent_id on folders
    for each row execute function folders_check_tree();

commit;
