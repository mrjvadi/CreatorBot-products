-- 0009: discovery, small user features, reports and the audit log (Lane D of PARITY.md).
--
--   code_votes   a real like / dislike per user per code (P-46). One row per
--                person, so a count is a count; pressing the same button again
--                deletes the row. Nothing here is a counter that could drift or
--                be set by hand (owner decision: no fake numbers).
--   reports      a user's report of a code to the admins (P-47). The code's slug
--                is copied in so the history survives the code being deleted.
--                At most one OPEN report per person per code.
--   audit_log    who did what to the bot, for the actions that cannot be undone
--                (bulk tools, resetting downloads, deleting a code from a
--                report). Append-only: the app role can read and insert, never
--                update or delete, so a compromised bot cannot rewrite history.
--   deliveries.counted
--                "reset downloads" clears the per-user LIMIT, not the history.
--                A reset row stays (its message ids still drive auto-delete and
--                the stats stay true) but stops counting toward the limit.

begin;

create table code_votes (
    instance_id text     not null default uploader_current_instance(),
    code_id     text     not null,
    telegram_id bigint   not null,
    value       smallint not null check (value in (-1, 1)),
    voted_at    timestamptz not null default now(),
    primary key (instance_id, code_id, telegram_id),
    foreign key (instance_id, code_id) references codes (instance_id, id) on delete cascade
);
create index code_votes_by_code on code_votes (instance_id, code_id, value);

create table reports (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    code_id     text   not null,
    code_slug   text   not null check (code_slug <> ''),
    reporter    bigint not null,
    created_at  timestamptz not null default now(),
    handled_by  bigint,
    handled_at  timestamptz,
    -- '' while open; otherwise what was done.
    action      text   not null default ''
        check (action in ('', 'dismissed', 'code_deleted', 'reporter_banned')),
    note        text   not null default '' check (length(note) <= 500),
    primary key (instance_id, id),
    constraint reports_handled_together check ((handled_at is null) = (handled_by is null)),
    constraint reports_action_when_handled check ((handled_at is null) = (action = ''))
);
-- one open report per person per code: pressing "report" twice is one report.
create unique index reports_one_open on reports (instance_id, code_id, reporter) where handled_at is null;
create index reports_by_time on reports (instance_id, created_at desc);

create table audit_log (
    instance_id text   not null default uploader_current_instance(),
    id          bigint generated always as identity,
    actor       bigint not null,
    action      text   not null check (length(action) between 1 and 64),
    target      text   not null default '' check (length(target) <= 200),
    detail      text   not null default '' check (length(detail) <= 1000),
    at          timestamptz not null default now(),
    primary key (instance_id, id)
);
create index audit_log_by_time on audit_log (instance_id, at desc);

alter table deliveries add column counted boolean not null default true;
create index deliveries_by_time on deliveries (instance_id, delivered_at);

do $$
declare
    t text;
begin
    foreach t in array array['code_votes', 'reports', 'audit_log']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t);
        execute format($p$
            create policy %I on %I
                using      (instance_id = uploader_current_instance())
                with check (instance_id = uploader_current_instance())
        $p$, t || '_tenant', t);
    end loop;
end $$;
grant select, insert, update, delete on code_votes, reports to uploader_app;
-- append-only: no update, no delete.
grant select, insert on audit_log to uploader_app;
grant usage on all sequences in schema public to uploader_app;

commit;
