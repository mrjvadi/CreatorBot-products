package bot_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// provider opens a page and has seen no payment yet.
type provider struct{}

func (provider) RoundTrip(q *http.Request) (*http.Response, error) {
	body := `{"result":100,"trackId":4711}`
	if strings.HasSuffix(q.URL.Path, "/verify") {
		body = `{"result":202}`
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// pageURL is where the message's link button goes.
func pageURL(m *shown) string {
	if m.kb != nil {
		for _, row := range m.kb.InlineKeyboard {
			for _, b := range row {
				if b.URL != "" {
					return b.URL
				}
			}
		}
	}
	return ""
}

// order starts a purchase of a product and returns the order.
func (r *rig) order(productID int) store.Order {
	r.t.Helper()
	r.say(cust, "/start")
	o, err := r.sales.StartBuy(context.Background(), cust, productID, r.loc.ID, "c")
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

func TestAGatewayIsAButtonWithItsPageAndIHavePaid(t *testing.T) {
	r := newRigSales(t, false, nil, func(o *sales.Options) {
		o.PublicURL, o.HTTP = "https://shop.example.com", &http.Client{Transport: provider{}}
		o.Switch = func(context.Context, string) bool { return true }
	})
	ctx := context.Background()
	if _, err := r.sales.Engine().SaveMethod(ctx, payments.MethodInput{Kind: "zibal", Enabled: true,
		Values: map[string]string{"merchant": "test-merchant"}}); err != nil {
		t.Fatal(err)
	}
	o := r.order(r.prod.ID)
	r.press(cust, fmt.Sprintf("y:b:%d", o.ID))
	r.press(cust, find(t, r.tg.last(cust), fmt.Sprintf("y:g:%d:zibal", o.ID)))
	screen := r.tg.last(cust)
	check := find(t, screen, "y:q:")
	if url := pageURL(screen); !strings.HasSuffix(url, "/start/4711") {
		t.Fatalf("no button opens the page: %q on %q", url, screen.text)
	}
	r.press(cust, check)
	if now := r.tg.last(cust); now.id != screen.id || r.accounts() != 0 {
		t.Fatal("an unpaid check left the page", now.text)
	}
}

func TestAWalletAddressPaymentIsProvenByItsHashAndDecided(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	const address = "UQBx3k9fQzAbcdefghijklmnopqrstuvwxyzABCDEF012345"
	if _, err := r.sales.Engine().SaveMethod(ctx, payments.MethodInput{Kind: payments.KindTON, Enabled: true,
		Values: map[string]string{payments.FieldAddress: address}}); err != nil {
		t.Fatal(err)
	}
	gb := 5
	prod, err := r.st.CreateProduct(ctx, store.ProductInput{Title: "ton", VolumeGB: &gb, Days: 30, PriceMinor: 2_000_000_000,
		Currency: "TON", Visible: true, LocationIDs: []int{r.loc.ID}})
	if err != nil {
		t.Fatal(err)
	}
	o := r.order(prod.ID)
	r.press(cust, fmt.Sprintf("y:b:%d", o.ID))
	r.press(cust, find(t, r.tg.last(cust), fmt.Sprintf("y:g:%d:ton", o.ID)))
	if text := r.tg.last(cust).text; !strings.Contains(text, address) {
		t.Fatal("no address:", text)
	}
	r.say(cust, "what?")
	hash := strings.Repeat("ab", 32)
	r.say(cust, hash)
	notice := r.tg.last(owner)
	if !strings.Contains(notice.text, hash) {
		t.Fatal("the admin does not see the transaction:", notice.text)
	}
	r.pressOn(owner, notice.id, find(t, notice, "pa:a:"))
	if r.accounts() != 1 {
		t.Fatal("approved and not delivered", r.tg.last(cust).text)
	}
}
