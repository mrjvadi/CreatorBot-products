-- 0021: link items (an https address delivered as a message with a URL button).
--
-- Expand-only: two nullable columns. A "link" item has no file_id of its own;
-- the store puts a marker in the old NOT NULL columns (like "ref" items), so no
-- constraint changes and an old binary reading such a row simply cannot send it.
-- The tenant policy and grants of code_items already cover the new columns.

alter table code_items
    add column link_url  text check (link_url is null or (length(link_url) <= 2000 and link_url like 'https://%')),
    add column link_text text check (link_text is null or length(link_text) <= 200),
    add constraint code_items_link_both_or_none check (
        (link_url is null) = (link_text is null)) not valid;
