package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// The codes and the invitations are kit's; this file is what the uploader adds:
// which orders take a code, and when a use and a reward are given back.

// The switches, both off until the owner turns them on.
const (
	SettingDiscountsOn     = "discount_codes_on"
	SettingReferralOn      = referral.KeyOn
	SettingReferralPercent = referral.KeyPercent
)

// growth is what the Store embeds: the methods of kit/discount and
// kit/referral. The aliases name the fields, since the Store has a Codes and a
// Lock of its own.
type growth struct {
	*discountCodes
	*referral.Program
}

type discountCodes = discount.Codes

func newGrowth(pool *pgxpool.Pool) growth {
	// kit reads a referenced row as a conflict, which this store's wrap does not
	wrapKit := func(op string, err error) error {
		if isForeignKeyViolation(err) {
			return fmt.Errorf("store: %s: %w", op, ErrConflict)
		}
		return wrap(op, err)
	}
	return growth{
		discountCodes: discount.New(discount.Config{DB: pool, Instance: "uploader_current_instance()", Wrap: wrapKit, Switch: SettingDiscountsOn}),
		Program:       referral.New(referral.Config{DB: pool, Wrap: wrapKit, ReversalReason: ReasonReversal}),
	}
}

// How orders are named in discount_uses and referral_rewards.
func paymentOrder(id int64) string    { return "p:" + itoa(id) }
func walletOrder(ledger int64) string { return "w:" + itoa(ledger) }

// item is what is being bought, at the price the database says now.
type item struct {
	price    int64
	currency pay.Currency
	ref      string
}

// itemTx reads the price of a plan, a series or an episode inside tx.
func itemTx(ctx context.Context, tx pgx.Tx, kind pay.Kind, planID, seriesID int64, codeID string) (item, error) {
	var it item
	var cur string
	switch kind {
	case pay.KindPlan:
		var active bool
		if err := tx.QueryRow(ctx, `select price_minor, currency, active from sub_plans where id = $1 and not system`, planID).
			Scan(&it.price, &cur, &active); err != nil {
			return item{}, err
		}
		if !active {
			return item{}, fmt.Errorf("%w: this plan is not on sale", ErrInvalid)
		}
		it.ref = "plan:" + itoa(planID)
	case pay.KindSeries, pay.KindEpisode:
		var whole, episode *int64
		var visible bool
		if err := tx.QueryRow(ctx, `select currency, price_series_minor, price_episode_minor, visible from series where id = $1`, seriesID).
			Scan(&cur, &whole, &episode, &visible); err != nil {
			return item{}, err
		}
		p := whole
		it.ref = "series:" + itoa(seriesID)
		if kind == pay.KindEpisode {
			p, it.ref = episode, "episode:"+codeID
			var in bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from codes where id = $1 and folder_id = any(`+subtreeSQL+`))`, codeID, seriesID).Scan(&in); err != nil {
				return item{}, err
			}
			if !in {
				return item{}, fmt.Errorf("%w: this episode is not in the series", ErrInvalid)
			}
		}
		if p == nil || !visible {
			return item{}, fmt.Errorf("%w: this is not for sale", ErrInvalid)
		}
		it.price = *p
	default:
		return item{}, fmt.Errorf("%w: not something that can be bought", ErrInvalid)
	}
	it.currency = pay.Currency(cur)
	return it, nil
}

// lockCodeTx checks a code against an item for a user and locks it.
func (s *Store) lockCodeTx(ctx context.Context, tx pgx.Tx, codeID int, user int64, it item, now time.Time) (discount.Quote, error) {
	return s.discountCodes.Lock(ctx, tx, discount.Ref{ID: codeID}, discount.Order{User: user, Base: it.price, Currency: string(it.currency)}, now)
}

// ItemPrice is what a plan, a series or an episode costs now.
func (s *Store) ItemPrice(ctx context.Context, kind pay.Kind, planID, seriesID int64, codeID string) (int64, pay.Currency, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, "", wrap("item price", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	it, err := itemTx(ctx, tx, kind, planID, seriesID, codeID)
	return it.price, it.currency, wrap("item price", err)
}

// insertDiscountedTx writes the payment row of an order with a code and
// records the use.
func (s *Store) insertDiscountedTx(ctx context.Context, tx pgx.Tx, user int64, subj pay.Subject, m pay.Method, forCode string,
	cur pay.Currency, q discount.Quote) (int64, error) {
	plan := subj.PlanID
	if subj.Kind != pay.KindPlan {
		var err error
		if plan, err = systemPlanID(ctx, tx); err != nil {
			return 0, err
		}
	}
	var id int64
	if err := tx.QueryRow(ctx, `
		insert into payments (telegram_id, plan_id, method, currency, amount_minor, for_code, kind, series_id, code_id, discount_minor, discount_code)
		values ($1, $2, $3, $4, $5, $6, $7, nullif($8::bigint, 0), nullif($9, ''), $10, $11)
		returning id`, user, plan, string(m), string(cur), q.Pay, forCode, string(subj.Kind), subj.SeriesID, subj.CodeID, q.Off, q.Code).Scan(&id); err != nil {
		return 0, err
	}
	return id, s.discountCodes.Use(ctx, tx, paymentOrder(id), q.ID, user)
}

// claimFreeTx grants an item a code made free: a confirmed payment of nothing.
func (s *Store) claimFreeTx(ctx context.Context, tx pgx.Tx, user int64, subj pay.Subject, cur pay.Currency, q discount.Quote, now time.Time) error {
	id, err := s.insertDiscountedTx(ctx, tx, user, subj, pay.Grant, "", cur, q)
	if err != nil {
		return err
	}
	p, err := lockPayment(ctx, tx, id)
	if err != nil {
		return err
	}
	return s.confirmTx(ctx, tx, p, 0, "", now)
}

// HeldPayments lists pending payments that hold a code and have no proof of
// money on the way: nothing typed or photographed for a manual method, no
// receipt for Stars, and any gateway attempt (the gateway must be asked before
// one is given up). user 0 and codeID 0 mean any; only those opened at or
// before olderThan.
func (s *Store) HeldPayments(ctx context.Context, user int64, codeID int, olderThan time.Time) ([]Payment, error) {
	rows, err := s.pool.Query(ctx, `select `+paymentColumns+paymentFrom+`
		where p.status = 'pending' and p.discount_code <> '' and ($1::bigint = 0 or p.telegram_id = $1)
		  and ($2::int = 0 or exists (select 1 from discount_uses u
		      where u.order_id = 'p:' || p.id and u.code_id = $2 and u.released_at is null))
		  and p.created_at <= $3
		  and (p.method in ('zarinpal', 'zibal') or (p.external_ref = '' and p.receipt_file_id is null))
		order by p.id limit 200`, user, codeID, olderThan)
	if err != nil {
		return nil, wrap("held payments", err)
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, wrap("held payments", err)
		}
		out = append(out, p)
	}
	return out, wrap("held payments", rows.Err())
}
