-- 0004_variants.sql — sub and dub of one episode are two assets, and a post
-- that only links to a bot tells what each link is.

-- sub | dub | '' — part of an item's and an asset's identity, like quality.
alter table items add column variant text not null default '';
alter table assets add column variant text not null default '';

-- What the source post says about the link an item came from (episode, season,
-- title, variant); it beats the file name. Empty for a post without links.
alter table items add column hint jsonb not null default '{}';
