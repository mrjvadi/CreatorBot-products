-- 0016_subs_validate.sql — 0015 added these keys NOT VALID; every row is
-- still null or a real sub, so checking them takes no write lock.
alter table products validate constraint products_sub_fk;
alter table services validate constraint services_sub_fk;
