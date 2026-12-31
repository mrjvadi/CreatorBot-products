-- 0020_display_host.sql — LAW-BOT-VPN-09: a display host keeps its kind in
-- its own column, so a backup (which never carries host data, it holds
-- addresses) cannot restore it as a real host.
alter table config_hosts add column display boolean not null default false;
update config_hosts set display = true where coalesce((data->>'display')::boolean, false);
