-- 0014: banning an id the bot has never seen must not make that id a member.
--
-- /ban <id> for a person who never talked to the bot used to insert a plain
-- users row, which then counted as a member, showed in the member list and
-- was part of the broadcast audience (even after /unban). Such a row is now
-- marked as a placeholder: it keeps the ban, but is not counted, not listed
-- unless the "banned" filter is asked for, and never a broadcast recipient.
-- The first time the person really talks to the bot the mark is cleared.

begin;

alter table users add column placeholder boolean not null default false;

commit;
