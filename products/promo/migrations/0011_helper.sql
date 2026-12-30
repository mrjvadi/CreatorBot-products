-- 0011: posting through the platform's helper bots (memberbot/SPEC-POSTER.md).
-- Expand-only: two new tables; the released binary never reads them.
create table helper_state (
    instance_id text        not null default promo_current_instance(),
    key_sealed  bytea       not null,
    updated_at  timestamptz not null default now(),
    primary key (instance_id)
);

-- Posts made at once through a helper, so the admin can remove them.
create table helper_posts (
    instance_id text        not null default promo_current_instance(),
    chat_id     bigint      not null check (chat_id < 0),
    message_id  bigint      not null,
    banner_id   integer     not null,
    helper      text        not null,
    posted_at   timestamptz not null default now(),
    primary key (instance_id, chat_id, message_id)
);

alter table helper_state enable row level security;
alter table helper_state force row level security;
create policy helper_state_tenant on helper_state
    using (instance_id = promo_current_instance())
    with check (instance_id = promo_current_instance());

alter table helper_posts enable row level security;
alter table helper_posts force row level security;
create policy helper_posts_tenant on helper_posts
    using (instance_id = promo_current_instance())
    with check (instance_id = promo_current_instance());

grant select, insert, update, delete on helper_state, helper_posts to promo_app;
