-- 0008_backup_crash_and_links.sql — a backup attempt that never finished is
-- counted (so it is visible and backed off), and a panel that would sell
-- without a subscription link is marked. Expand-only.

-- Raised when an automatic attempt is claimed, back to 0 when it finishes.
alter table backup_config add column unfinished integer not null default 0 check (unfinished >= 0);

-- Set by the health check.
alter table panels add column no_links boolean not null default false;
