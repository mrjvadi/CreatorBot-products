package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// shown is one thing the bot put on a chat.
type shown struct {
	chat, id int64
	text     string
	kb       *tg.InlineKeyboardMarkup
	kind     string // "msg", "photo", "file"
	edited   bool
}

// fakeTG is Telegram in memory.
type fakeTG struct {
	mu       sync.Mutex
	next     int64
	msgs     map[int64]*shown // by message id
	order    []int64
	invoices []string
	answers  []string
	failFile bool
	// refuse makes Telegram reject a message it matches, as a bad text.
	refuse func(text string) bool
}

func newTG() *fakeTG { return &fakeTG{next: 100, msgs: map[int64]*shown{}} }

func (f *fakeTG) add(s *shown) tg.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	s.id = f.next
	f.msgs[s.id] = s
	f.order = append(f.order, s.id)
	return tg.Message{MessageID: s.id, Chat: tg.Chat{ID: s.chat}}
}

func (f *fakeTG) GetUpdatesFor(context.Context, int64, time.Duration, []string) ([]tg.Update, error) {
	return nil, nil
}
func (f *fakeTG) SendMessage(_ context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if f.refuse != nil && f.refuse(text) {
		return tg.Message{}, &tg.APIError{Code: 400, Description: "Bad Request: can't parse entities"}
	}
	return f.add(&shown{chat: chat, text: text, kb: kb, kind: "msg"}), nil
}
func (f *fakeTG) EditMessageText(_ context.Context, chat, id int64, text string, kb *tg.InlineKeyboardMarkup) error {
	return f.edit(chat, id, text, kb)
}

func (f *fakeTG) edit(chat, id int64, text string, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs[id]
	if m == nil || m.chat != chat {
		return fmt.Errorf("message to edit not found")
	}
	m.text, m.kb, m.edited = text, kb, true
	return nil
}
func (f *fakeTG) EditMessageCaption(_ context.Context, chat, id int64, text string, kb *tg.InlineKeyboardMarkup) error {
	return f.edit(chat, id, text, kb)
}
func (f *fakeTG) AnswerCallbackQuery(_ context.Context, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if text != "" {
		f.answers = append(f.answers, text)
	}
	return nil
}
func (f *fakeTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error) {
	if f.failFile {
		return tg.Message{}, fmt.Errorf("wrong file identifier")
	}
	return f.add(&shown{chat: chat, text: caption, kb: o.ReplyMarkup, kind: "file:" + fileID}), nil
}
func (f *fakeTG) SendPhoto(_ context.Context, chat int64, _ string, data []byte, caption string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if len(data) < 8 || string(data[1:4]) != "PNG" {
		return tg.Message{}, fmt.Errorf("not a PNG")
	}
	return f.add(&shown{chat: chat, text: caption, kb: kb, kind: "photo"}), nil
}
func (f *fakeTG) SendInvoice(_ context.Context, chat int64, _, _, payload string, stars int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invoices = append(f.invoices, fmt.Sprintf("%d:%s:%d", chat, payload, stars))
	return nil
}

// to lists what a chat has seen, oldest first.
func (f *fakeTG) to(chat int64) []*shown {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*shown
	for _, id := range f.order {
		if m := f.msgs[id]; m.chat == chat {
			c := *m
			out = append(out, &c)
		}
	}
	return out
}

func (f *fakeTG) last(chat int64) *shown {
	l := f.to(chat)
	if len(l) == 0 {
		return &shown{}
	}
	return l[len(l)-1]
}

func (f *fakeTG) text(chat int64) string { return f.last(chat).text }

// buttons lists the callback data of a message's keyboard.
func buttons(m *shown) []string {
	var out []string
	if m.kb != nil {
		for _, row := range m.kb.InlineKeyboard {
			for _, b := range row {
				out = append(out, b.CallbackData)
			}
		}
	}
	return out
}

// find returns the first button data with the prefix.
func find(t *testing.T, m *shown, prefix string) string {
	t.Helper()
	for _, d := range buttons(m) {
		if strings.HasPrefix(d, prefix) {
			return d
		}
	}
	t.Fatalf("no button %q on %q (have %v)", prefix, m.text, buttons(m))
	return ""
}

type rig struct {
	t      *testing.T
	st     *store.Store
	b      *bot.Bot
	sales  *sales.Sales
	tg     *fakeTG
	panels map[int]*fake.Panel
	now    time.Time
	loc    store.Location
	prod   store.Product
	pid    int
	upd    int64
	nameN  int
	note   *bot.Notifier
	db     testdb.DB
}

const (
	// as big as real Telegram ids: a parameter Postgres reads as 32 bits must fail here
	owner = int64(7_000_000_001)
	cust  = int64(7_000_000_007)
	other = int64(8)
)

func newRig(t *testing.T) *rig { return newRigPage(t, false) }

// newRigPage is newRig with the instance's own subscription page on.
func newRigPage(t *testing.T, page bool) *rig { return newRigWith(t, page, nil) }

// newRigWith is newRigPage with the bot's configuration changed by set.
func newRigWith(t *testing.T, page bool, set func(*bot.Config, *store.Store)) *rig {
	t.Helper()
	return newRigSales(t, page, set, nil)
}

// newRigSales is newRigWith with the sales flows' options changed by opt.
func newRigSales(t *testing.T, page bool, set func(*bot.Config, *store.Store), opt func(*sales.Options)) *rig {
	t.Helper()
	ctx := context.Background()
	box, _ := secretbox.New(strings.Repeat("aa", 32))
	db := testdb.New(t)
	st, err := store.Open(ctx, db.AppDSN, "inst_B", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	r := &rig{t: t, db: db, st: st, tg: newTG(), panels: map[int]*fake.Panel{}, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	if err := st.EnsureOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreatePanel(ctx, store.PanelInput{Name: "de", Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
		Secrets: store.Secrets{BaseURL: "https://x.example.com", Username: "a", Password: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	r.pid = p.ID
	r.panels[p.ID] = fake.New(func() time.Time { return r.now })
	_ = st.SetHealth(ctx, p.ID, store.HealthResult{Healthy: true, At: r.now, NextAt: r.now.Add(time.Minute)})
	r.loc, _ = st.CreateLocation(ctx, store.LocationInput{Label: "آلمان", Visible: true, PanelIDs: []int{p.ID}})
	gb := 10
	r.prod, err = st.CreateProduct(ctx, store.ProductInput{Title: "ماهانه", VolumeGB: &gb, Days: 30, PriceMinor: 1000, Currency: "IRT", Visible: true, LocationIDs: []int{r.loc.ID}})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	note := bot.NewNotifier()
	options := sales.Options{Store: st, Notifier: note, Now: func() time.Time { return r.now }, Log: log,
		Open: func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil },
		Rand: func(n int) string { r.nameN++; return fmt.Sprintf("%0*d", n, r.nameN) }}
	if opt != nil {
		opt(&options)
	}
	s, err := sales.New(options)
	if err != nil {
		t.Fatal(err)
	}
	cfg := bot.Config{Username: "my_vpn_bot", Links: &delivery.Resolver{Tokens: st, PageOn: page, PublicURL: "https://shop.example.com"}}
	if set != nil {
		set(&cfg, st)
	}
	bt, err := bot.New(r.tg, st, s, cfg, func() time.Time { return r.now }, log)
	if err != nil {
		t.Fatal(err)
	}
	note.Bind(bt)
	r.note = note
	r.sales = s
	r.b = bt
	return r
}

func (r *rig) fund(user, amount int64) {
	r.t.Helper()
	if _, _, err := r.st.EnsureUser(context.Background(), user, "u"); err != nil {
		r.t.Fatal(err)
	}
	if _, _, err := r.st.AdjustWallet(context.Background(), user, "IRT", amount, owner, "seed"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) handle(u tg.Update) {
	r.upd++
	u.UpdateID = r.upd
	r.b.Handle(context.Background(), u)
}

func (r *rig) say(user int64, text string) {
	r.handle(tg.Update{Message: &tg.Message{MessageID: r.upd + 5000, From: &tg.User{ID: user, Username: fmt.Sprintf("u%d", user)},
		Chat: tg.Chat{ID: user, Type: "private"}, Text: text}})
}

func (r *rig) photo(user int64, fileID, uniq string) {
	r.handle(tg.Update{Message: &tg.Message{MessageID: r.upd + 5000, From: &tg.User{ID: user}, Chat: tg.Chat{ID: user, Type: "private"},
		Photo: []tg.FileRef{{FileID: fileID + "-s", FileUniqueID: uniq + "-s"}, {FileID: fileID, FileUniqueID: uniq}}}})
}

// press taps a button on the last message the user saw.
func (r *rig) press(user int64, data string) {
	r.pressOn(user, r.tg.last(user).id, data)
}

func (r *rig) pressOn(user, msg int64, data string) {
	r.handle(tg.Update{CallbackQuery: &tg.CallbackQuery{ID: fmt.Sprintf("cb%d", r.upd+1), From: tg.User{ID: user, Username: fmt.Sprintf("u%d", user)},
		Message: &tg.Message{MessageID: msg, Chat: tg.Chat{ID: user, Type: "private"}}, Data: data}})
}

func (r *rig) accounts() int {
	n := 0
	for _, p := range r.panels {
		n += len(p.Users())
	}
	return n
}

var _ = admin.Full
