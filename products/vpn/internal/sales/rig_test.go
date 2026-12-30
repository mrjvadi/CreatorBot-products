package sales_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// recorder is a Notifier that remembers what was said.
type recorder struct {
	mu        sync.Mutex
	users     map[int64][]string
	admins    []string
	delivered []sales.Outcome
	receipts  []store.Payment
	decided   []string
}

func (r *recorder) Tell(ctx context.Context, u int64, note botcopy.Note) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[u] = append(r.users[u], shipped.HTML(ctx, u, note.Key, note.Values))
}
func (r *recorder) Speaking(ctx context.Context, _ int64) context.Context { return ctx }
func (r *recorder) NotifyAdmins(ctx context.Context, say func(context.Context) string) {
	text := say(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.admins = append(r.admins, text)
}
func (r *recorder) Delivered(_ context.Context, o sales.Outcome) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.delivered = append(r.delivered, o)
}
func (r *recorder) ReceiptSubmitted(_ context.Context, p store.Payment) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.receipts = append(r.receipts, p)
}
func (r *recorder) PaymentDecided(_ context.Context, p store.Payment, ok bool, by int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.decided = append(r.decided, fmt.Sprintf("%d:%v:%d", p.ID, ok, by))
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.delivered)
}

type rig struct {
	t      *testing.T
	st     *store.Store
	s      *sales.Sales
	rec    *recorder
	panels map[int]*fake.Panel
	now    time.Time
	nameN  int
	loc    store.Location
	prod   store.Product
	pids   []int
	dsn    string
}

func (r *rig) clock() time.Time { return r.now }

func newRig(t *testing.T, panels int) *rig {
	t.Helper()
	ctx := context.Background()
	box, err := secretbox.New(strings.Repeat("cd", 32))
	if err != nil {
		t.Fatal(err)
	}
	dsn := testdb.New(t).AppDSN
	st, err := store.Open(ctx, dsn, "inst_S", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	r := &rig{t: t, dsn: dsn, st: st, rec: &recorder{users: map[int64][]string{}}, panels: map[int]*fake.Panel{},
		now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	for i := range panels {
		p, err := st.CreatePanel(ctx, store.PanelInput{Name: fmt.Sprintf("p%d", i), Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
			Secrets: store.Secrets{BaseURL: "https://x.example.com", Username: "a", Password: "b"}})
		if err != nil {
			t.Fatal(err)
		}
		r.pids = append(r.pids, p.ID)
		r.panels[p.ID] = fake.New(r.clock)
		r.setHealth(p.ID, true)
	}
	r.loc, err = st.CreateLocation(ctx, store.LocationInput{Label: "آلمان", Visible: true, PanelIDs: r.pids})
	if err != nil {
		t.Fatal(err)
	}
	gb := 10
	r.prod, err = st.CreateProduct(ctx, store.ProductInput{Title: "ماهانه 10 گیگ", VolumeGB: &gb, Days: 30, PriceMinor: 1000,
		Currency: "IRT", Visible: true, LocationIDs: []int{r.loc.ID}})
	if err != nil {
		t.Fatal(err)
	}
	r.s, err = sales.New(sales.Options{Store: st, Notifier: r.rec, Now: r.clock,
		Open: func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil },
		Rand: func(n int) string { r.nameN++; return fmt.Sprintf("%0*d", n, r.nameN) },
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{7, 8} {
		if _, _, err := st.EnsureUser(ctx, u, "user"); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *rig) setHealth(id int, ok bool) {
	r.t.Helper()
	res := store.HealthResult{Healthy: ok, At: r.now, NextAt: r.now.Add(time.Minute)}
	if !ok {
		res.ErrClass, res.FailStreak = "unavailable", 1
	}
	if err := r.st.SetHealth(context.Background(), id, res); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) fund(user, amount int64) {
	r.t.Helper()
	if _, _, err := r.st.AdjustWallet(context.Background(), user, "IRT", amount, 1, "seed"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) balance(user int64) int64 {
	r.t.Helper()
	b, err := r.st.WalletBalance(context.Background(), user, "IRT")
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

// buy opens an order and pays it from the wallet.
func (r *rig) buy(user int64, key string) (sales.Outcome, error) {
	r.t.Helper()
	o, err := r.s.StartBuy(context.Background(), user, r.prod.ID, r.loc.ID, key)
	if err != nil {
		return sales.Outcome{}, err
	}
	return r.s.PayWithWallet(context.Background(), o.ID, user)
}

func (r *rig) accounts() int {
	n := 0
	for _, p := range r.panels {
		n += len(p.Users())
	}
	return n
}

// shipped is the words as they ship, built once.
var shipped = botcopy.Default()
