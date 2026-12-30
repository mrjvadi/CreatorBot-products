-- 0017_sub_info_lines.sql — lines of a sub that only show text in the app's
-- list. A table of its own: older bots read sub_items.config_id as a number
-- and must keep working. sort is the place in the sub, shared with sub_items.
create table sub_info_lines (
    instance_id text    not null default vpn_current_instance(),
    id          bigint  generated always as identity,
    sub_id      bigint  not null,
    sort        integer not null default 0,
    text        text    not null check (char_length(text) between 1 and 128),
    enabled     boolean not null default true,
    primary key (instance_id, id),
    foreign key (instance_id, sub_id) references subs (instance_id, id) on delete cascade
);
create index sub_info_lines_by_sub on sub_info_lines (instance_id, sub_id);

alter table sub_info_lines enable row level security;
alter table sub_info_lines force row level security;
create policy sub_info_lines_tenant on sub_info_lines
    using (instance_id = vpn_current_instance()) with check (instance_id = vpn_current_instance());

grant select, insert, update, delete on sub_info_lines to vpn_app;
