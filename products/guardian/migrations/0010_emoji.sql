-- 0010: the custom emoji a bot keeps (products/kit/emojilib). Expand-only: one
-- new table; the released binary never reads it.
create table emoji_items (
    instance_id text        not null default guardian_current_instance(),
    emoji_id    text        not null check (emoji_id ~ '^[1-9][0-9]{0,19}$'),
    alt         text        not null check (octet_length(alt) between 1 and 40),
    set_name    text        not null default '' check (char_length(set_name) <= 64),
    kind        text        not null check (kind in ('static', 'animated', 'video')),
    repaint     boolean     not null default false,
    source      text        not null check (source in ('message', 'link', 'pick')),
    added_by    bigint      not null,
    added_at    timestamptz not null default now(),
    primary key (instance_id, emoji_id)
);
create index emoji_items_recent on emoji_items (instance_id, added_at desc, emoji_id);

alter table emoji_items enable row level security;
alter table emoji_items force row level security;
create policy emoji_items_tenant on emoji_items
    using (instance_id = guardian_current_instance())
    with check (instance_id = guardian_current_instance());
grant select, insert, delete on emoji_items to guardian_app;
