-- Lost report events are marked, not silent (kit/runreport SchemaLoss).
alter table report_runs add column lost integer not null default 0;
alter table report_runs add column lost_at timestamptz;
alter table report_gaps add column by_loss boolean not null default false;
