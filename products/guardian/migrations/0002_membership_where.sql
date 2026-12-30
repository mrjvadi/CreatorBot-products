-- 0002: where forced-channel membership is checked, per uploader (SPEC section 7).
--
-- Exactly one place per connection: the guardian (default) or the uploader.
-- 'guardian'  the guardian shows and checks its locks; the uploader does not
--             ask again for people who come with a ticket.
-- 'uploader'  the guardian shows no locks for links of this target and goes
--             straight to the button; the uploader checks its own.
-- Robot check, rate limit and bans stay in the guardian either way. An
-- external target has no uploader behind it, so it is always 'guardian'
-- (the store refuses anything else). Expand-only: a defaulted column.

alter table targets add column membership text not null default 'guardian';
alter table targets add constraint targets_membership_check check (membership in ('guardian', 'uploader')) not valid;
