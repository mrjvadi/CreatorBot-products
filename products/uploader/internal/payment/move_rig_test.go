package payment_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// oddCard is a number the earlier version accepted and a new form would not.
const oddCard = "603799123456"

// legacy is the data an earlier version left: written only by its own paths.
type legacy struct {
	paid, review, open, rejected, gateway store.Payment
}

func (r *rig) legacyData(t *testing.T) (l legacy) {
	t.Helper()
	ctx := context.Background()
	for k, v := range map[string]string{
		"pay.on.card": "1", payment.KeyCardNumber: oddCard, payment.KeyCardHolder: "Holder",
		"pay.on.ton": "0", payment.KeyTONAddr: "UQDtonAddressForTheShopOfTheRenter1234567890",
		"pay.on.zibal": "1",
	} {
		if err := r.st.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	box, _ := secretbox.New(keyHex)
	if err := r.st.PutGatewaySecret(ctx, box, "zibal", secretValue); err != nil {
		t.Fatal(err)
	}
	row := func(user int64, m pay.Method) store.Payment {
		p, err := storetest.CreatePayment(ctx, r.st, user, r.plan.ID, m, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	receipt := func(p store.Payment, picture string) {
		if _, err := storetest.SubmitReceipt(ctx, r.st, p.ID, p.TelegramID, "file-"+picture, picture, "photo"); err != nil {
			t.Fatal(err)
		}
	}
	l.paid, l.review, l.open, l.rejected = row(11, pay.Card), row(12, pay.Card), row(13, pay.Card), row(14, pay.Card)
	receipt(l.paid, "a")
	receipt(l.review, "b")
	if _, _, err := storetest.ConfirmPayment(ctx, r.st, l.paid.ID, 1, "", *clock); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.RejectPayment(ctx, r.st, l.rejected.ID, 1, *clock); err != nil {
		t.Fatal(err)
	}
	l.gateway = row(15, pay.Zibal)
	if _, err := r.sql(t, "update payments set authority='555', external_ref='555', amount_minor=50000 where id=$1", l.gateway.ID); err != nil {
		t.Fatal(err)
	}
	return l
}

// sql runs a statement as the database owner, inside this instance.
func (r *rig) sql(t *testing.T, q string, args ...any) (string, error) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance','inst_pay',false)`); err != nil {
		t.Fatal(err)
	}
	if args == nil || q[:6] == "select" {
		var out string
		err := conn.QueryRow(ctx, q, args...).Scan(&out)
		return out, err
	}
	_, err = conn.Exec(ctx, q, args...)
	return "", err
}

func (r *rig) state(t *testing.T, id int64) payments.State {
	t.Helper()
	p, err := r.svc.Engine().Payment(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p.State
}

func (r *rig) expiry(t *testing.T, user int64) string {
	t.Helper()
	subs, err := r.st.UserSubscriptions(context.Background(), user, *clock)
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 {
		return ""
	}
	return subs[0].ExpiresAt.String()
}

func (r *rig) takeOver(t *testing.T) {
	t.Helper()
	if err := r.svc.TakeOver(context.Background()); err != nil {
		t.Fatal(err)
	}
}
