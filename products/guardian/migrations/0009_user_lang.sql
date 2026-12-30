-- 0009: the language a user chose, while the owner lets users choose
-- (products/kit/lang). Expand-only: one new table; the released binary never
-- reads it.
create table bot_user_lang (
    instance_id text   not null default guardian_current_instance(),
    user_id     bigint not null,
    lang        text   not null check (lang ~ '^[a-z]{2,8}$'),
    primary key (instance_id, user_id)
);

alter table bot_user_lang enable row level security;
alter table bot_user_lang force row level security;
create policy bot_user_lang_tenant on bot_user_lang
    using (instance_id = guardian_current_instance())
    with check (instance_id = guardian_current_instance());
grant select, insert, update, delete on bot_user_lang to guardian_app;
