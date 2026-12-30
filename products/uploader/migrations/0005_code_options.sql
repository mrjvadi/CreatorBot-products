-- 0005: the columns the parity lanes share (Lane 0 of PARITY.md).
--
-- Additive only. Every column is nullable or defaulted, so every row that
-- exists before this migration stays valid and the bot behaves exactly as it
-- did. No new table, so no new policy: the columns live on codes and
-- code_items, which already have RLS forced (0001) and their grants.
--
-- Why they land together: SaveCode, scanCode and codeColumns are edited once,
-- here, so the lanes that use these columns (A authoring, B delivery
-- rendering, G storage/restore) never touch those functions.

begin;

alter table codes
    -- Lane B: Telegram's protect_content on every message of this code.
    add column protect_content boolean not null default false,
    -- Lane B (D-12): stop after this many deliveries in total. NULL: no cap.
    add column max_total_deliveries int check (max_total_deliveries is null or max_total_deliveries > 0),
    -- Lane A/F: manual order in lists. Ties fall back to created_at.
    add column sort_order int not null default 0;

alter table code_items
    -- Lane B: the caption's formatting as Telegram MessageEntity JSON, so
    -- bold/links/spoilers survive upload and are re-sent with caption_entities.
    add column caption_entities jsonb not null default '[]'
        check (jsonb_typeof(caption_entities) = 'array'),
    -- Lane B: a video cover. A file_id belongs to one token, so the cover
    -- carries its own fingerprint (UP-05); all three or none.
    add column cover_file_id           text,
    add column cover_unique_id         text,
    add column cover_token_fingerprint text,
    -- Lane G: where the storage channel holds a copy of this item (copyMessage
    -- addresses a message by chat and id, not by file_id). Both or neither.
    add column storage_chat_id    bigint,
    add column storage_message_id bigint,
    -- Lane B: show_caption_above_media (photo, video, animation only).
    add column caption_above boolean not null default false,

    add constraint code_items_cover_all_or_none check (
        (cover_file_id is null and cover_unique_id is null and cover_token_fingerprint is null)
        or (cover_file_id <> '' and cover_unique_id <> '' and coalesce(length(cover_token_fingerprint) = 16, false))),
    add constraint code_items_storage_both_or_none check (
        (storage_chat_id is null) = (storage_message_id is null));
-- (A CHECK passes when its expression is NULL, so the cover check coalesces.)

commit;
