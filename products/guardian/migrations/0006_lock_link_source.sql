-- 0006: who provides a lock's join link (products/kit/joinlink). Expand-only:
-- existing locks are the admin's own with the link they already have, and the
-- released binary never reads the column.
alter table locks add column link_source text not null default 'own' check (link_source in ('own', 'bot'));
