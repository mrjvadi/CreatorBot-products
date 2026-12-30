-- 0003_groups.sql — every file belongs to a title group, and a bot flow that
-- walks a bot's buttons remembers where it has been.

-- The group a file belongs to: every episode and quality of one series, every
-- quality of one film year. Filled by the pipeline; rows from before this
-- migration are filled once at startup.
alter table items add column group_key text not null default '';
alter table assets add column group_key text not null default '';

-- Buttons already pressed in the bot's conversation ("<message>|<screen>|<text>")
-- and how many pages (seasons, next-page buttons) were opened, on the item that
-- leads the flow. Pressing is a Telegram write and happens at most once.
alter table items add column crawl_clicked text[] not null default '{}';
alter table items add column crawl_pages integer not null default 0;

create index items_review_group_idx on items (group_key, id) where state = 'review';
create index items_group_idx on items (group_key) where group_key <> '';
create index items_post_idx on items (source_id, post_id);
create index assets_group_idx on assets (group_key, cursor);
