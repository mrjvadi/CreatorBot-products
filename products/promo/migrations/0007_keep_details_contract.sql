-- contract: requires >= 0.1.0
-- 0007: join counts and invite links stay when their ad is removed. Dropping a
-- constraint is a contract step by the rules; no binary relies on these keys,
-- and every released one keeps working without them.
alter table ad_invites drop constraint ad_invites_instance_id_ad_id_fkey;
alter table ad_daily_joins drop constraint ad_daily_joins_instance_id_ad_id_fkey;
