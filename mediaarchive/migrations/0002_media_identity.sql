-- What tgagent now reports for every message: whether Telegram protects the
-- content, and the ids of the messages of one album (the lead included), so an
-- album is one item and is forwarded in one call.
alter table items add column no_forwards boolean not null default false;
alter table items add column album_ids bigint[] not null default '{}';
