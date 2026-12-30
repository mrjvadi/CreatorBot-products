-- A picture the customer said is not a receipt: the payments open then are not
-- asked about again until the customer says they have a receipt. A previous
-- release ignores the column.
alter table payments add column proof_declined boolean not null default false;
