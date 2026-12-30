-- 0017: the ad plans pulled from the customer's promo bot (platform-contracts link/v1).
--
-- Expand-only: one new table, the DDL of products/kit/promoplan/schema.sql with
-- this product's names. promoplan.AssertSchema keeps it equal to the kit.

create table promo_plans (
    instance_id text        not null default uploader_current_instance(),
    provider    text        not null check (provider ~ '^[a-z2-7]{26}$'),
    rev         bigint      not null check (rev >= 0),
    valid_until timestamptz not null,
    plan        jsonb       not null,
    pulled_at   timestamptz not null,
    primary key (instance_id, provider)
);

alter table promo_plans enable row level security;
alter table promo_plans force row level security;
create policy promo_plans_tenant on promo_plans
    using (instance_id = uploader_current_instance())
    with check (instance_id = uploader_current_instance());
grant select, insert, update, delete on promo_plans to uploader_app;
