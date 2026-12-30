-- 0027: bringing files in: importing a range of channel posts, and grouping
-- files that arrive together.
--
-- Expand-only: four new tables. None of them holds anything a restore needs:
-- they are work in progress, and the setting that switches grouping on lives
-- in settings.

create table import_jobs (
    instance_id     text   not null default uploader_current_instance(),
    id              bigint generated always as identity,
    user_id         bigint not null,
    -- what the admin named ("@name" or "-100123") and what it resolved to
    source_ref      text   not null check (source_ref <> '' and length(source_ref) <= 64),
    source_chat_id  bigint not null default 0,
    source_title    text   not null default '',
    first_id        bigint not null check (first_id > 0),
    last_id         bigint not null,
    next_id         bigint not null,
    mode            text   not null check (mode in ('one', 'each')),
    state           text   not null default 'running' check (state in ('running', 'done', 'cancelled', 'failed')),
    reason          text   not null default '',
    found           int    not null default 0,
    skipped         int    not null default 0,
    failed          int    not null default 0,
    codes           int    not null default 0,
    attempts        int    not null default 0,
    next_run_at     timestamptz not null default now(),
    progress_msg_id bigint not null default 0,
    reported        boolean not null default false,
    created_at      timestamptz not null default now(),
    finished_at     timestamptz,
    primary key (instance_id, id),
    check (last_id >= first_id and last_id - first_id < 200)
);
-- One running job per instance.
create unique index import_jobs_running on import_jobs (instance_id) where state = 'running';

create table import_posts (
    instance_id text   not null default uploader_current_instance(),
    job_id      bigint not null,
    message_id  bigint not null,
    outcome     text   not null check (outcome in ('item', 'skipped', 'failed')),
    item        jsonb,
    album       text   not null default '',
    class       text   not null default '',
    posted_at   bigint not null default 0,
    primary key (instance_id, job_id, message_id),
    foreign key (instance_id, job_id) references import_jobs (instance_id, id) on delete cascade,
    check ((outcome = 'item') = (item is not null))
);

create table intake_batches (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    user_id     bigint not null,
    state       text   not null default 'collecting' check (state in ('collecting', 'proposed', 'building', 'done', 'cancelled')),
    mode        text   not null default '' check (mode in ('', 'proposed', 'one', 'each')),
    due_at      timestamptz not null,
    menu_msg_id bigint not null default 0,
    created_at  timestamptz not null default now(),
    primary key (instance_id, id)
);
-- A person has one batch still collecting.
create unique index intake_batches_open on intake_batches (instance_id, user_id) where state = 'collecting';
create index intake_batches_due on intake_batches (instance_id, state, due_at);

create table intake_files (
    instance_id text   not null default uploader_current_instance(),
    batch_id    bigint not null,
    user_id     bigint not null,
    message_id  bigint not null,
    message     jsonb  not null,
    primary key (instance_id, batch_id, message_id),
    -- Telegram may deliver an update again after a restart
    unique (instance_id, user_id, message_id),
    foreign key (instance_id, batch_id) references intake_batches (instance_id, id) on delete cascade
);

do $$
declare
    t text;
begin
    foreach t in array array['import_jobs', 'import_posts', 'intake_batches', 'intake_files']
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
