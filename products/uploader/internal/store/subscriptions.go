package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Subscription is what a user holds.
type Subscription struct {
	TelegramID int64
	PlanID     int64
	PlanTitle  string
	StartsAt   time.Time
	ExpiresAt  time.Time
}

// HasEntitlement reports whether the user holds an unexpired subscription:
// to the given plan, or to any plan when planID is 0. This is what the
// evidence provider calls.
func (s *Store) HasEntitlement(ctx context.Context, user, planID int64, now time.Time) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `select exists(select 1 from subscriptions
		where telegram_id = $1 and expires_at > $3 and ($2::bigint = 0 or plan_id = $2))`, user, planID, now).Scan(&ok)
	return ok, wrap("check entitlement", err)
}

// UserSubscriptions lists a user's unexpired subscriptions.
func (s *Store) UserSubscriptions(ctx context.Context, user int64, now time.Time) ([]Subscription, error) {
	return s.subs(ctx, `where sb.telegram_id = $1 and sb.expires_at > $2 order by sb.expires_at desc limit 20`, user, now)
}

// Subscribers lists subscriptions, soonest-to-expire first among the live
// ones; activeOnly hides expired. limit is capped at 200.
func (s *Store) Subscribers(ctx context.Context, activeOnly bool, now time.Time, limit int) ([]Subscription, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return s.subs(ctx, `where ($1::bool = false or sb.expires_at > $2) order by sb.expires_at desc limit `+fmt.Sprint(limit), activeOnly, now)
}

func (s *Store) subs(ctx context.Context, tail string, args ...any) ([]Subscription, error) {
	rows, err := s.pool.Query(ctx, `select sb.telegram_id, sb.plan_id, coalesce(sp.title,''), sb.starts_at, sb.expires_at
		from subscriptions sb left join sub_plans sp on sp.instance_id = sb.instance_id and sp.id = sb.plan_id `+tail, args...)
	if err != nil {
		return nil, wrap("list subscriptions", err)
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		var x Subscription
		if err := rows.Scan(&x.TelegramID, &x.PlanID, &x.PlanTitle, &x.StartsAt, &x.ExpiresAt); err != nil {
			return nil, wrap("list subscriptions", err)
		}
		out = append(out, x)
	}
	return out, wrap("list subscriptions", rows.Err())
}

// RevokeSubscription ends a user's subscription to a plan now.
func (s *Store) RevokeSubscription(ctx context.Context, user, planID int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "subscription.revoke", itoa(user), "plan "+itoa(planID))
		}
	}()
	tag, err := s.pool.Exec(ctx, `delete from subscriptions where telegram_id=$1 and plan_id=$2`, user, planID)
	if err != nil {
		return wrap("revoke subscription", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("revoke subscription", pgx.ErrNoRows)
	}
	return nil
}

// UserDeliveryTotal counts every delivery a user ever received: the free
// quota before the paywall.
func (s *Store) UserDeliveryTotal(ctx context.Context, user int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from deliveries where telegram_id = $1`, user).Scan(&n)
	return n, wrap("count deliveries", err)
}

// SetEntitlement sets (or, with "", clears) one code's entitlement.
func (s *Store) SetEntitlement(ctx context.Context, codeID, ent string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "paywall.set", codeID, ent)
		}
	}()
	if _, _, err := pay.ParseEntitlement(ent); err != nil {
		return fmt.Errorf("the paywall is off, any plan, or plan:<id>: %w", ErrInvalid)
	}
	var v any
	if ent != "" {
		v = ent
	}
	tag, err := s.pool.Exec(ctx, `update codes set entitlement = $2, updated_at = now() where id = $1`, codeID, v)
	if err != nil {
		return wrap("set entitlement", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("set entitlement", pgx.ErrNoRows)
	}
	return nil
}

// SetAllEntitlements sets the entitlement of EVERY code (the global
// "paid access required" switch) and returns how many were changed.
func (s *Store) SetAllEntitlements(ctx context.Context, ent string) (rres int, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "paywall.set_all", "", ent)
		}
	}()
	if _, _, err := pay.ParseEntitlement(ent); err != nil {
		return 0, fmt.Errorf("the paywall is off, any plan, or plan:<id>: %w", ErrInvalid)
	}
	var v any
	if ent != "" {
		v = ent
	}
	tag, err := s.pool.Exec(ctx, `update codes set entitlement = $1, updated_at = now() where entitlement is distinct from $1`, v)
	return int(tag.RowsAffected()), wrap("set entitlements", err)
}
