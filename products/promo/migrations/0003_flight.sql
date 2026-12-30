-- 0003_flight.sql — at-most-once posting. Before a step creates a message in a
-- channel, the send records which job is about to do it; a job that is
-- reclaimed after a crash finds the mark and does not post again.

alter table reservations
    add column flight_job  bigint not null default 0,
    add column flight_step text   not null default '',
    add column flight_at   timestamptz;
