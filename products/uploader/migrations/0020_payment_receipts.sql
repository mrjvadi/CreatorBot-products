-- 0020: receipt photos, tracked bot messages, lifetime plans.
--
-- Expand-only: new columns with defaults or nullable, one new table. An old
-- binary ignores every new column and keeps reading the plans it always did.
--
--   payments.receipt_file_id  the Telegram file_id of the receipt photo (or image
--                             document) a card-to-card payer sent instead of a
--                             tracking code. The photo's file_unique_id is the
--                             payment's external_ref ("photo:<id>"), so the
--                             existing unique index refuses the same photo twice.
--   payments.receipt_kind     '' (a text reference), 'photo' or 'document'.
--   sub_plans.lifetime        a plan that never ends. duration_days stays a
--                             positive number (3650) so the old CHECK and an old
--                             binary still read the row; the new code reads
--                             `lifetime` first and reports 0 days.
--   payment_messages          the bot messages that show a payment (the payer's
--                             "waiting" message and every admin notice), so a
--                             decision can edit them all.

alter table sub_plans add column lifetime boolean not null default false;

alter table payments
    add column receipt_file_id text check (receipt_file_id is null or length(receipt_file_id) <= 256),
    add column receipt_kind    text not null default '' check (receipt_kind in ('', 'photo', 'document'));

create table payment_messages (
    instance_id text   not null default uploader_current_instance(),
    payment_id  bigint not null,
    chat_id     bigint not null,
    message_id  bigint not null,
    role        text   not null check (role in ('user', 'admin')),
    -- the message carries media: its text is a caption (editMessageCaption)
    media       boolean not null default false,
    created_at  timestamptz not null default now(),
    primary key (instance_id, payment_id, chat_id, message_id),
    foreign key (instance_id, payment_id) references payments (instance_id, id) on delete cascade
);

alter table payment_messages enable row level security;
alter table payment_messages force row level security;
create policy payment_messages_tenant on payment_messages
    using (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on payment_messages to uploader_app;
