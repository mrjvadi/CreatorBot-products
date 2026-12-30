-- 0004: who provides a channel's join link (products/kit/joinlink).
-- Expand-only; the released binary never reads the columns.
--
-- Existing channels are 'own' with the link they already have. link_legacy
-- marks them: until somebody chooses a source in the panel, a private one that
-- has no link still gets one as it did before. Adding the column as true and
-- then changing the default marks exactly the rows that exist now, without an
-- update that row-level security would hide from the migration role.
alter table channels add column link_source text not null default 'own' check (link_source in ('own', 'bot'));
alter table channels add column link_legacy boolean not null default true;
alter table channels alter column link_legacy set default false;
