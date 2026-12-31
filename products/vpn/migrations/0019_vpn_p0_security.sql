-- 0019_vpn_p0_security.sql — LAW-BOT-VPN-08: pinned panel certificates and
-- subscription tokens that are never stored in plaintext.
--
-- cert_pin: SHA-256 leaf fingerprint the owner accepted for a self-signed
-- panel; empty until first use records it, cleared when the address changes.
alter table panels add column cert_pin text not null default '';
-- plain_http: the panel address is http, shown as a permanent badge; the
-- scheme itself lives only in the sealed config, this is just the flag.
alter table panels add column plain_http boolean not null default false;

-- Subscription page tokens: lookup by hash, display from the sealed copy.
-- The hash backfill is deterministic SQL; the sealed copy needs the
-- instance key, so the application backfills it at start and then nulls
-- sub_token. The plaintext column is dropped in a later release once every
-- instance reports zero plaintext rows.
alter table services add column sub_token_hash bytea;
alter table services add column sub_token_sealed bytea;
update services
   set sub_token_hash = sha256(convert_to(sub_token, 'UTF8'))
 where sub_token is not null and sub_token_hash is null;
create unique index services_sub_token_hash
    on services (instance_id, sub_token_hash) where sub_token_hash is not null;
