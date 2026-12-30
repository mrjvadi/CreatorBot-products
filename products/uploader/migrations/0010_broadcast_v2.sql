-- 0010: broadcast v2 (Lane E).
--
-- A broadcast is no longer only text. Four kinds share one queue and one
-- cursor:
--
--   text     the admin's words (plain, or HTML when parse_html is set)
--   copy     copyMessage of a message the admin sent to the bot
--   forward  forwardMessage of the same
--   code     a code's items, delivered to everyone
--
-- copy and forward need a Telegram message, which only exists once the admin
-- has sent it to the bot. That makes two extra states before 'queued':
-- 'awaiting' (the draft is waiting for the message) and 'ready' (the message
-- arrived, the admin has not confirmed). 'failed' is a run that cannot go on
-- (the source message is gone), as opposed to 'cancelled' (an admin's choice).
--
-- broadcast_messages keeps one row per message, not per user: a code
-- broadcast sends several messages to one user, and delete-now must reach all
-- of them. delete_at is NULL for a message nobody scheduled for deletion; it
-- is still recorded so "delete now" can find it later.

begin;

alter table broadcasts drop constraint broadcasts_text_check;
alter table broadcasts drop constraint broadcasts_status_check;

alter table broadcasts
    add column kind text not null default 'text'
        check (kind in ('text', 'copy', 'forward', 'code')),
    add column src_chat_id    bigint,
    add column src_message_id bigint,
    add column code_id        text,
    -- Pin the (first) message in each recipient's chat; failure is non-fatal.
    add column pin            boolean not null default false,
    -- Text only: send as HTML instead of plain text.
    add column parse_html     boolean not null default false,
    -- Set when an admin asked for every sent message to be deleted now.
    add column delete_requested_at timestamptz,
    -- Set while the loop waits out a 429; the panel shows it.
    add column limited_until  timestamptz,
    add column last_error     text not null default '',
    -- The Telegram message the loop keeps editing with live progress.
    add column notify_chat    bigint,
    add column notify_message bigint;

alter table broadcasts add constraint broadcasts_text_check
    check (length(text) <= 4000 and (kind <> 'text' or text <> ''));

alter table broadcasts add constraint broadcasts_status_check
    check (status in ('awaiting', 'ready', 'queued', 'running', 'done', 'cancelled', 'failed'));

-- What each kind must (and must not) carry.
alter table broadcasts add constraint broadcasts_kind_shape check (
       (kind = 'text'
            and src_chat_id is null and src_message_id is null and code_id is null)
    or (kind in ('copy', 'forward') and code_id is null
            and ((src_chat_id is not null and src_message_id is not null)
                 or status in ('awaiting', 'cancelled', 'failed')))
    or (kind = 'code' and src_chat_id is null and src_message_id is null
            and (code_id is not null or status in ('done', 'cancelled', 'failed')))
);

-- Deleting a code must not be blocked by, or leave a half-valid, broadcast:
-- anything still open for it is cancelled first, then the link is nulled.
alter table broadcasts add constraint broadcasts_code_fk
    foreign key (instance_id, code_id) references codes (instance_id, id)
    on delete set null (code_id);

create function broadcasts_cancel_for_code() returns trigger
language plpgsql as $$
begin
    update broadcasts
       set status = 'cancelled', finished_at = now(),
           last_error = 'the code was deleted'
     where instance_id = old.instance_id and code_id = old.id
       and status in ('awaiting', 'ready', 'queued', 'running');
    return old;
end $$;

create trigger broadcasts_cancel_for_code before delete on codes
    for each row execute function broadcasts_cancel_for_code();

create index broadcasts_drafts on broadcasts (instance_id, created_by, created_at desc)
    where status in ('awaiting', 'ready');

-- One row per message.
alter table broadcast_messages drop constraint broadcast_messages_pkey;
alter table broadcast_messages add primary key (instance_id, broadcast_id, telegram_id, message_id);
alter table broadcast_messages alter column delete_at drop not null;

commit;
