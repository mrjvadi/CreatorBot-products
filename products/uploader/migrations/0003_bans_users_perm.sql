-- 0003: admins can ban people, and "manage users" is its own permission.
--
-- Two kinds of "cannot reach" now live on users, and they are not the same:
-- blocked_at (0002) is the user's decision — they blocked the bot; banned_at
-- is the admin's. A banned user still talks to the bot and is refused; a
-- blocked one is silent. Broadcasts skip both.

begin;

alter table users
    add column banned_at  timestamptz,
    add column banned_by  bigint,
    add column ban_reason text not null default '';

create index users_banned on users (instance_id, banned_at) where banned_at is not null;

-- Banning, unbanning and messaging a person is user management, which is
-- not the same trust as editing codes. Existing non-owner admins get it off;
-- the owner has everything regardless of flags.
alter table admins add column manage_users boolean not null default false;

commit;
