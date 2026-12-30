-- 0018: code items that reference a message of the shared archive group.
--
-- Expand-only: two nullable columns. A "ref" item has no file_id of its own;
-- the store puts a marker in the old NOT NULL columns, so no constraint changes
-- and an old binary reading such a row simply cannot send it. The tenant policy
-- and grants of code_items already cover the new columns. The check is NOT VALID
-- (no old row has either column) and still holds for every new row.

alter table code_items
    add column ref_chat_id    bigint,
    add column ref_message_id bigint,
    add constraint code_items_ref_both_or_none check (
        (ref_chat_id is null) = (ref_message_id is null)) not valid;
