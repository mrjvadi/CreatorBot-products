package store

import (
	"context"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// GatewayPageLife is how long an attempt an earlier version opened at a
// gateway is still asked about by itself.
const GatewayPageLife = 24 * time.Hour

// stale are the payments rows the engine has no record of, or an outdated one:
// made before it, or decided by an older version after a rollback.
const stale = ` left join pay_details d on d.instance_id = p.instance_id and d.payment_id = p.id
	left join discount_uses u on u.instance_id = p.instance_id and u.order_id = 'p:' || p.id
	where p.method <> 'grant' and p.id > $1 and (d.payment_id is null
		or p.status in ('confirmed', 'rejected', 'refunded') and d.state <> case p.status when 'confirmed' then 'paid' else p.status end
		or d.state = 'open' and p.status = 'failed'
		or d.state = 'open' and p.status = 'pending' and p.method in ('card', 'ton', 'tron')
		   and (p.external_ref <> '' or p.receipt_file_id is not null))
	order by p.id limit $2`

// LegacyPayments is the next batch of payments to hand to the engine, after
// the payment id `after`; an empty batch ends the walk.
func (s *Store) LegacyPayments(ctx context.Context, after int64, limit int) ([]payments.Imported, error) {
	rows, err := s.pool.Query(ctx, `select p.id, coalesce(u.code_id, 0) from payments p`+stale, after, limit)
	if err != nil {
		return nil, wrap("list earlier payments", err)
	}
	defer rows.Close()
	type ref struct {
		id   int64
		code int
	}
	var refs []ref
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.id, &r.code); err != nil {
			return nil, wrap("list earlier payments", err)
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("list earlier payments", err)
	}
	out := make([]payments.Imported, 0, len(refs))
	for _, r := range refs {
		p, err := s.Payment(ctx, r.id)
		if err != nil {
			return nil, err
		}
		out = append(out, imported(p, r.code))
	}
	return out, nil
}

// imported is a payments row as the engine takes it over.
func imported(p Payment, code int) payments.Imported {
	subj := pay.Subject{Kind: p.Kind, PlanID: p.PlanID, SeriesID: p.SeriesID, CodeID: p.CodeID,
		Currency: p.Currency, Amount: p.AmountMinor, DiscountID: code}
	title := p.Subject
	if p.Kind == pay.KindTopup {
		title = TopupTitle()
	}
	e := payments.Payment{ID: p.ID, Order: pay.Order{Subject: subj, ForCode: p.ForCode}.Ref(), User: p.TelegramID,
		Kind: string(p.Method), State: stateOf(p), Price: p.AmountMinor, Currency: string(p.Currency),
		Asked: p.AmountMinor, AskedCurrency: string(p.Currency), Title: title, ReceiptFile: p.ReceiptFileID,
		ReceiptKind: p.ReceiptKind, Lapsed: p.CodeLapsed, DecidedBy: p.DecidedBy, DecidedAt: p.DecidedAt, CreatedAt: p.CreatedAt}
	in := payments.Imported{Payment: e}
	switch {
	case p.Method.Gateway():
		in.ProviderRef, in.PageUntil = p.Authority, p.CreatedAt.Add(GatewayPageLife)
	default: // the receipt, the hash or the Stars charge id
		in.Payment.Reference = p.ExternalRef
	}
	return in
}

func stateOf(p Payment) payments.State {
	switch p.Status {
	case pay.Confirmed:
		return payments.Paid
	case pay.Failed:
		return payments.Failed
	case pay.Rejected:
		return payments.Rejected
	case pay.Refunded:
		return payments.Refunded
	}
	if p.Method.Manual() && (p.ExternalRef != "" || p.ReceiptFileID != "") {
		return payments.Review
	}
	return payments.Open
}
