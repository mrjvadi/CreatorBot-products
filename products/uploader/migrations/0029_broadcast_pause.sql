-- 0029: broadcasts move to kit/broadcast.
--
-- The person being sent to is recorded before the send, so a crash never sends
-- to anyone twice, and a broadcast can be paused. The cursor keeps its meaning
-- (everyone up to it was tried), so a broadcast running during the upgrade, or
-- during a return to the older version, goes on where it was. A paused one is
-- stored as 'ready' with paused_at set: the older version shows it as waiting
-- to be confirmed and never sends it by itself.
--
-- Expand-only: two nullable columns.

alter table broadcasts add column in_flight bigint;
alter table broadcasts add column paused_at timestamptz;
