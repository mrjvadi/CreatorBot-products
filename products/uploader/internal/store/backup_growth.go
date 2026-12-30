package store

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/backup"
)

// Discount codes and invitations in a backup. Payments and balances are not in
// the file, so the orders a use or a reward names may not exist where it is
// restored; such an order is renamed so that no later payment here can be
// mistaken for it.

// settledUse leaves out the uses a payment still pending only reserves.
const settledUse = `not exists (select 1 from payments p where u.order_id = 'p:' || p.id and p.status = 'pending')`

func backupGrowth(ctx context.Context, tx pgx.Tx) (g backup.Growth, err error) {
	if g.Discounts, g.DiscountUses, err = discount.Export(ctx, tx, settledUse); err != nil {
		return g, wrap("backup", err)
	}
	g.Invitations, g.ReferralRewards, err = referral.Export(ctx, tx)
	return g, wrap("backup", err)
}

// localOrder keeps an order's name when this instance has that order for that
// user, and otherwise marks it as coming from a file ("x:p12").
func localOrder(ctx context.Context, tx pgx.Tx, order string, user int64) (string, error) {
	kind, num, ok := strings.Cut(order, ":")
	if kind == "x" {
		return order, nil
	}
	table := map[string]string{"p": "payments", "w": "wallet_ledger"}[kind]
	if id, err := strconv.ParseInt(num, 10, 64); ok && err == nil && table != "" {
		var found bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from `+table+` where id = $1 and telegram_id = $2)`, id, user).Scan(&found); err != nil {
			return "", err
		}
		if found {
			return order, nil
		}
	}
	out := "x:" + kind + num
	if len(out) > 32 {
		return "", errors.New("an order name in the file is too long")
	}
	return out, nil
}

const insertInvited = `insert into users (telegram_id, invited_by, placeholder) values ($1, $2, true)
	on conflict (instance_id, telegram_id) do nothing`

func (r *restorer) growth(ctx context.Context) error {
	g := r.d.Growth
	codes, err := discount.Import(ctx, r.tx, g.Discounts, g.DiscountUses, r.o.Policy == PolicyOverwrite, localOrder)
	if err != nil {
		return wrap("restore discounts", err)
	}
	r.res.DiscountsSet, r.res.DiscountUsesAdded = codes.Codes, codes.Uses
	for _, c := range codes.Skipped {
		r.res.problem("discount", c, "not restored: the code is not valid")
	}
	r.res.InvitationsAdded, r.res.RewardsAdded, err = referral.Import(ctx, r.tx, g.Invitations, g.ReferralRewards, insertInvited, localOrder)
	return wrap("restore referrals", err)
}
