-- 0019: what each delivery sent, by role, and the delay it was promised.
--
-- Expand-only: new columns with defaults. An old row has no recorded delay, so
-- the sweep falls back to the code's current setting for it; an old binary
-- ignores every new column and keeps deleting message_ids as before.
--
--   carrier_ids        the messages that carry the "send again" button; they are
--                      never auto-deleted, so the button always stays reachable.
--   delete_after_s     the delay in force when the files were sent.
--   resend             the send-again button was on for this delivery.
--   resend_notice_sent the one short "file deleted" message was already posted.

alter table deliveries
    add column carrier_ids        bigint[] not null default '{}',
    add column delete_after_s     int check (delete_after_s is null or delete_after_s >= 0),
    add column resend             boolean  not null default false,
    add column resend_notice_sent boolean  not null default false;
