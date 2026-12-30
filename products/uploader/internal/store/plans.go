package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Lane P (0013): plans, payments, subscriptions. The renter sells access to
// their own users; nothing here touches platform money.

// ── plans ──────────────────────────────────────────────────────────────────

const planColumns = `id, title, price_minor, currency, duration_days, lifetime, active, sort_order`

// lifetimeStoredDays is what duration_days holds for a lifetime plan: the
// column's CHECK (1..3650) and an older binary still read the row, while the
// lifetime flag is what the current code trusts.
const lifetimeStoredDays = 3650

// planDays maps a plan's days to the (duration_days, lifetime) column pair.
func planDays(days int) (stored int, lifetime bool) {
	if days == pay.LifetimeDays {
		return lifetimeStoredDays, true
	}
	return days, false
}

func scanPlan(row pgx.Row) (pay.Plan, error) {
	var p pay.Plan
	var cur string
	var lifetime bool
	err := row.Scan(&p.ID, &p.Title, &p.PriceMinor, &cur, &p.DurationDays, &lifetime, &p.Active, &p.SortOrder)
	p.Currency = pay.Currency(cur)
	if lifetime {
		p.DurationDays = pay.LifetimeDays
	}
	return p, err
}

// Plans lists plans in display order; onlyActive hides switched-off ones.
func (s *Store) Plans(ctx context.Context, onlyActive bool) ([]pay.Plan, error) {
	rows, err := s.pool.Query(ctx, `select `+planColumns+` from sub_plans
		where not system and ($1 = false or active) order by sort_order, id`, onlyActive)
	if err != nil {
		return nil, wrap("list plans", err)
	}
	defer rows.Close()
	out := []pay.Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, wrap("list plans", err)
		}
		out = append(out, p)
	}
	return out, wrap("list plans", rows.Err())
}

// Plan reads one plan or ErrNotFound.
func (s *Store) Plan(ctx context.Context, id int64) (pay.Plan, error) {
	p, err := scanPlan(s.pool.QueryRow(ctx, `select `+planColumns+` from sub_plans where id = $1`, id))
	return p, wrap("read plan", err)
}

// CreatePlan validates and inserts a plan.
func (s *Store) CreatePlan(ctx context.Context, p pay.Plan) (rres pay.Plan, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "plan.create", itoa(rres.ID), rres.Title)
		}
	}()
	if err := p.Validate(); err != nil {
		return pay.Plan{}, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	days, lifetime := planDays(p.DurationDays)
	out, err := scanPlan(s.pool.QueryRow(ctx, `
		insert into sub_plans (title, price_minor, currency, duration_days, lifetime, active, sort_order)
		values ($1,$2,$3,$4,$5,$6,$7) returning `+planColumns,
		p.Title, p.PriceMinor, string(p.Currency), days, lifetime, p.Active, p.SortOrder))
	return out, wrap("create plan", err)
}

// UpdatePlan replaces a plan's editable fields. Changing the currency or the
// price of a plan with pending payments is allowed: each payment stores the
// amount it was opened with.
func (s *Store) UpdatePlan(ctx context.Context, p pay.Plan) (rres pay.Plan, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "plan.update", itoa(p.ID), "")
		}
	}()
	if err := p.Validate(); err != nil {
		return pay.Plan{}, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	days, lifetime := planDays(p.DurationDays)
	out, err := scanPlan(s.pool.QueryRow(ctx, `
		update sub_plans set title=$2, price_minor=$3, currency=$4, duration_days=$5, lifetime=$6, active=$7, sort_order=$8
		 where id=$1 returning `+planColumns,
		p.ID, p.Title, p.PriceMinor, string(p.Currency), days, lifetime, p.Active, p.SortOrder))
	return out, wrap("update plan", err)
}

// ErrPlanInUse is returned by DeletePlan for a plan that payments, subscribers
// or codes still refer to. Switch it off instead.
var ErrPlanInUse = fmt.Errorf("the plan is in use; switch it off instead: %w", ErrConflict)

// DeletePlan removes a plan nothing refers to.
func (s *Store) DeletePlan(ctx context.Context, id int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "plan.delete", itoa(id), "")
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("delete plan", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var used bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from codes where entitlement = 'plan:' || $1::bigint::text)`, id).Scan(&used); err != nil {
		return wrap("delete plan", err)
	}
	if used {
		return ErrPlanInUse
	}
	tag, err := tx.Exec(ctx, `delete from sub_plans where id = $1`, id)
	if err != nil {
		if isForeignKeyViolation(err) {
			return ErrPlanInUse
		}
		return wrap("delete plan", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("delete plan", pgx.ErrNoRows)
	}
	return wrap("delete plan", tx.Commit(ctx))
}

// ── payments ───────────────────────────────────────────────────────────────
