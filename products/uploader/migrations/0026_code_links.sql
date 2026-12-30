-- 0026: several named links per code.
--
-- A link is a second address of a code: random, never derived from the code's
-- own name, with its own on/off, expiry and limit of people. One row per
-- person and link says whether they opened it, hold one of its places, and
-- received the files. Expand-only: the released binary ignores all of it.


alter table codes add column named_links_only boolean not null default false;

create table code_links (
    instance_id text        not null default uploader_current_instance(),
    id          bigint      generated always as identity,
    code_id     text        not null,
    payload     text        not null check (payload ~ '^[a-z0-9]{16}$'),
    name        text        not null check (char_length(name) between 1 and 64),
    active      boolean     not null default true,
    expires_at  timestamptz,
    max_people  int         check (max_people is null or max_people > 0),
    created_by  bigint      not null default 0,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id),
    unique (instance_id, payload),
    foreign key (instance_id, code_id) references codes (instance_id, id) on delete cascade
);
create index code_links_by_code on code_links (instance_id, code_id);

create table code_link_people (
    instance_id text        not null default uploader_current_instance(),
    link_id     bigint      not null,
    telegram_id bigint      not null,
    opened_at   timestamptz not null default now(),
    -- holds one of the link's places (taken before the files are sent).
    claimed_at  timestamptz,
    received_at timestamptz,
    downloads   int         not null default 0,
    primary key (instance_id, link_id, telegram_id),
    foreign key (instance_id, link_id) references code_links (instance_id, id) on delete cascade
);

-- The link a delivery came through, so "send again" goes back through it. No
-- foreign key on purpose: a delivery of a deleted link must still say that it
-- came through one.
alter table deliveries add column link_id bigint;

-- A new code (or folder) may not take a link's payload: links are looked up
-- last, so it would silently steal the link.
create function uploader_slug_is_not_a_link() returns trigger language plpgsql as $$
begin
    if exists (select 1 from code_links where payload = new.slug) then
        raise exception 'this name is the address of a link'
            using errcode = 'unique_violation', constraint = 'code_links_payload';
    end if;
    return new;
end $$;
create trigger codes_slug_not_a_link before insert or update of slug on codes
    for each row execute function uploader_slug_is_not_a_link();
create trigger folders_slug_not_a_link before insert or update of slug on folders
    for each row execute function uploader_slug_is_not_a_link();

do $$
declare
    t text;
begin
    foreach t in array array['code_links', 'code_link_people']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format($p$
            create policy %I on %I
                using      (instance_id = uploader_current_instance())
                with check (instance_id = uploader_current_instance())
        $p$, t || '_tenant', t);
        execute format('grant select, insert, update, delete on %I to uploader_app', t);
    end loop;
end $$;
grant usage on all sequences in schema public to uploader_app;

