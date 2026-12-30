package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Payment is one attempt to buy a plan.
type Payment struct {
	ID          int64
	TelegramID  int64
	PlanID      int64
	PlanTitle   string
	Method      pay.Method
	Currency    pay.Currency
	AmountMinor int64
	Status      pay.Status
	Authority   string
	ExternalRef string
	TxHash      string
	ForCode     string
	CreatedAt   time.Time
	DecidedBy   int64 // 0: the system (a verified gateway, a Stars receipt)
	DecidedAt   time.Time
	// ReceiptFileID is the Telegram file_id of the receipt a card payer sent
	// (ReceiptKind "photo" or "document"); "" for a payment with a text reference.
	ReceiptFileID string
	ReceiptKind   string
	// Kind is what the payment buys; SeriesID and CodeID say which series and
	// episode for the series kinds. Subject is the title shown to people.
	Kind     pay.Kind
	SeriesID int64
	CodeID   string
	Subject  string
	// DiscountCode and Discount say what a code took off; AmountMinor is what
	// is charged.
	DiscountCode string
	Discount     int64
	// CodeLapsed: the attempt was closed to free its code, and the payer's
	// money or proof of it arrived afterwards. AmountMinor is still what they
	// were shown.
	CodeLapsed bool
}

const paymentColumns = `p.id, p.telegram_id, p.plan_id, coalesce(sp.title,''), coalesce(nullif(p.gateway_kind,''), p.method), p.currency, p.amount_minor, p.status,
	p.authority, p.external_ref, p.tx_hash, p.for_code, p.created_at, coalesce(p.decided_by,0), p.decided_at,
	coalesce(p.receipt_file_id,''), p.receipt_kind, p.kind, coalesce(p.series_id,0), coalesce(p.code_id,''),
	case p.kind when 'plan' then coalesce(sp.title,'') when 'series' then coalesce(se.title,'') when 'episode' then coalesce(se.title,'') || ' · ' || coalesce(c.title,'') else '' end,
	p.discount_code, p.discount_minor, p.code_lapsed`

const paymentFrom = ` from payments p left join sub_plans sp on sp.instance_id = p.instance_id and sp.id = p.plan_id
	left join series se on se.instance_id = p.instance_id and se.id = p.series_id
	left join codes c on c.instance_id = p.instance_id and c.id = p.code_id `

func scanPayment(row pgx.Row) (Payment, error) {
	var p Payment
	var method, cur, status, kind string
	var decided *time.Time
	err := row.Scan(&p.ID, &p.TelegramID, &p.PlanID, &p.PlanTitle, &method, &cur, &p.AmountMinor, &status,
		&p.Authority, &p.ExternalRef, &p.TxHash, &p.ForCode, &p.CreatedAt, &p.DecidedBy, &decided, &p.ReceiptFileID, &p.ReceiptKind,
		&kind, &p.SeriesID, &p.CodeID, &p.Subject, &p.DiscountCode, &p.Discount, &p.CodeLapsed)
	p.Method, p.Currency, p.Status, p.Kind = pay.Method(method), pay.Currency(cur), pay.Status(status), pay.Kind(kind)
	p.DecidedAt = timeOrZero(decided)
	if p.Kind != pay.KindPlan {
		p.PlanTitle = "" // the hidden system plan has no title worth showing
	}
	return p, err
}

// Payment reads one or ErrNotFound.
func (s *Store) Payment(ctx context.Context, id int64) (Payment, error) {
	p, err := scanPayment(s.pool.QueryRow(ctx, `select `+paymentColumns+paymentFrom+`where p.id = $1`, id))
	return p, wrap("read payment", err)
}

// systemPlanID is the instance's hidden plan that the payments of the other
// kinds (top-up, series, episode) point at, so every reader that thinks "a
// payment buys a plan" still finds one. It is created on first use.
func systemPlanID(ctx context.Context, q dbq) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		with ins as (
			insert into sub_plans (title, price_minor, currency, duration_days, active, system)
			values ('system', 1, 'IRT', 1, false, true)
			on conflict (instance_id) where system do nothing
			returning id)
		select id from ins union all select id from sub_plans where system limit 1`).Scan(&id)
	return id, err
}

// PaymentMessage is one bot message that shows a payment.
type PaymentMessage struct {
	ChatID    int64
	MessageID int64
	Role      string // "user" or "admin"
	Media     bool   // the text is a caption
}

// RecordPaymentMessage remembers a message that shows a payment so a decision
// can edit it. Recording the same message twice is a no-op.
func (s *Store) RecordPaymentMessage(ctx context.Context, paymentID int64, m PaymentMessage) error {
	_, err := s.pool.Exec(ctx, `
		insert into payment_messages (payment_id, chat_id, message_id, role, media)
		values ($1,$2,$3,$4,$5) on conflict do nothing`, paymentID, m.ChatID, m.MessageID, m.Role, m.Media)
	return wrap("record payment message", err)
}

// PaymentMessages lists the messages recorded for a payment, oldest first.
func (s *Store) PaymentMessages(ctx context.Context, paymentID int64) ([]PaymentMessage, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, message_id, role, media from payment_messages
		where payment_id = $1 order by created_at, message_id`, paymentID)
	if err != nil {
		return nil, wrap("list payment messages", err)
	}
	defer rows.Close()
	out := []PaymentMessage{}
	for rows.Next() {
		var m PaymentMessage
		if err := rows.Scan(&m.ChatID, &m.MessageID, &m.Role, &m.Media); err != nil {
			return nil, wrap("list payment messages", err)
		}
		out = append(out, m)
	}
	return out, wrap("list payment messages", rows.Err())
}

// PaymentFilter narrows ListPayments. Zero values mean "any".
type PaymentFilter struct {
	Status     pay.Status
	Method     pay.Method
	TelegramID int64
	Before     int64 // keyset: ids below this
	Limit      int
}

// Payments lists newest first.
func (s *Store) Payments(ctx context.Context, f PaymentFilter) ([]Payment, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, err := s.pool.Query(ctx, `select `+paymentColumns+paymentFrom+`
		where ($1 = '' or p.status = $1) and ($2 = '' or coalesce(nullif(p.gateway_kind,''), p.method) = $2)
		  and ($3::bigint = 0 or p.telegram_id = $3) and ($4::bigint = 0 or p.id < $4)
		order by p.id desc limit $5`,
		string(f.Status), string(f.Method), f.TelegramID, f.Before, f.Limit)
	if err != nil {
		return nil, wrap("list payments", err)
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, wrap("list payments", err)
		}
		out = append(out, p)
	}
	return out, wrap("list payments", rows.Err())
}

// PendingCount is how many payments wait for a decision.
func (s *Store) PendingCount(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from payments where status='pending' and method in ('card','ton','tron') and external_ref <> ''`).Scan(&n)
	return n, wrap("count pending", err)
}

// lockPayment reads a payment FOR UPDATE inside tx.
func lockPayment(ctx context.Context, tx pgx.Tx, id int64) (Payment, error) {
	p, err := scanPayment(tx.QueryRow(ctx, `select `+paymentColumns+paymentFrom+`where p.id = $1 for update of p`, id))
	return p, err
}
