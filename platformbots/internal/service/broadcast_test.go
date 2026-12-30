package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/pbotcast"
)

const posts = "/b/wallet/api/broadcasts"

// chats is Telegram as a bot's send loop sees it.
type chats struct {
	mu    sync.Mutex
	got   map[int64]int
	fail  map[int64][]error // answers before the message gets through
	after func(total int)
}

func (c *chats) SendMessageOpts(_ context.Context, chat int64, _ string, _ tg.SendOpts) (tg.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if queued := c.fail[chat]; len(queued) > 0 {
		c.fail[chat] = queued[1:]
		return tg.Message{}, queued[0]
	}
	c.got[chat]++
	total := 0
	for _, n := range c.got {
		total += n
	}
	if c.after != nil {
		c.after(total)
	}
	return tg.Message{MessageID: int64(total)}, nil
}

func (c *chats) SendMessage(ctx context.Context, chat int64, text string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	return c.SendMessageOpts(ctx, chat, text, tg.SendOpts{})
}

func (c *chats) SendFileOpts(context.Context, int64, string, string, string, tg.SendOpts) (tg.Message, error) {
	return tg.Message{}, errors.New("not used")
}

func (c *chats) counts() map[int64]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[int64]int{}
	for k, v := range c.got {
		out[k] = v
	}
	return out
}

// served is a rig answering over a real NATS server, and what the wallet bot
// would ask it with.
func served(t *testing.T) (*rig, pbotcast.Calls) {
	t.Helper()
	r := setup(t)
	srv, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatal(err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats did not start")
	}
	t.Cleanup(srv.Shutdown)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	connect := func(name string) *natsx.Conn {
		c, err := natsx.Connect(srv.ClientURL(), name, quiet)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	if err := r.s.Serve(connect("platformbots")); err != nil {
		t.Fatal(err)
	}
	return r, pbotcast.NATS(connect("walletbot"), pbotv1.Wallet, "secret")
}

// drive is one life of the bot's send loop.
func drive(t *testing.T, ctx context.Context, calls pbotcast.Calls, api *chats) {
	t.Helper()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	send := broadcast.Telegram{Client: api, Options: api, Log: quiet, Sleep: func(context.Context, time.Duration) {}}
	o := pbotcast.Options(pbotcast.NewQueue(calls, quiet), send, func() bool { return true }, quiet)
	o.Sleep, o.Pace = func(context.Context, time.Duration) {}, time.Nanosecond
	runner, err := broadcast.NewRunner(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Drive(ctx); err != nil {
		t.Fatal(err)
	}
}

// people starts the wallet bot for the operator and users 1..n, and imports
// one person from history (900).
func (r *rig) people(t *testing.T, n int) {
	t.Helper()
	for _, id := range append([]int64{owner}, seq(n)...) {
		r.s.seen(context.Background(), pbotv1.Wallet, pbotv1.Seen{Caller: caller(pbotv1.Wallet), User: id})
	}
	r.wallet(t, "POST", "/b/wallet/api/history", `{"users":[{"id":900,"first":"2026-10-01T00:00:00Z","last":"2026-10-01T00:00:00Z"}]}`, http.StatusOK)
}

func seq(n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(i + 1)
	}
	return out
}

func body(audience, key string) string {
	return fmt.Sprintf(`{"text":"سلام","audience":%q,"key":%q}`, audience, key)
}

// tested sends the test copy and lets the bot deliver it.
func (r *rig) tested(t *testing.T, calls pbotcast.Calls) {
	t.Helper()
	r.wallet(t, "POST", posts, body("test", ""), http.StatusCreated)
	api := &chats{got: map[int64]int{}}
	drive(t, context.Background(), calls, api)
	if got := api.counts(); len(got) != 1 || got[owner] != 1 {
		t.Fatal("a test reached", got)
	}
}

func (r *rig) post(t *testing.T, id int64) broadcast.Post {
	t.Helper()
	p, err := r.s.tenants[pbotv1.Wallet].messages.Broadcast(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAMessageGoesOutOnlyAfterItsTestAndIsCountedAsItWent(t *testing.T) {
	r, calls := served(t)
	r.people(t, 5)
	refused := r.wallet(t, "POST", posts, body("all", "k1"), http.StatusBadRequest)
	if refused["error"] != "test_first" {
		t.Fatal(refused)
	}
	r.tested(t, calls)

	out := r.wallet(t, "POST", posts, body("all", "k1"), http.StatusCreated)
	again := r.wallet(t, "POST", posts, body("all", "k1"), http.StatusCreated)
	if out["id"] != again["id"] {
		t.Fatal("a repeated request made a second message", out, again)
	}
	id := int64(out["id"].(float64))
	api := &chats{got: map[int64]int{}, fail: map[int64][]error{
		2: {&tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}},
		3: {&tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: time.Second}},
		4: {&tg.APIError{Code: 400, Description: "Bad Request: chat not found"}},
		5: {&tg.APIError{Code: 400, Description: "Bad Request: PEER_ID_INVALID_TEXT"}},
	}}
	drive(t, context.Background(), calls, api)
	got := api.counts()
	if len(got) != 3 || got[owner] != 1 || got[1] != 1 || got[3] != 1 {
		t.Fatal("reached", got)
	}
	p := r.post(t, id)
	if p.Status != broadcast.PostDone || p.Total != 6 || p.Sent != 3 || p.Blocked != 2 || p.Failed != 1 || p.Unknown != 0 {
		t.Fatalf("%+v", p)
	}
	counts := r.wallet(t, "GET", "/b/wallet/api/overview", "", http.StatusOK)["counts"].(map[string]any)
	if counts["blocked"] != 2.0 || counts["reachable"] != 4.0 || counts["reachable_all"] != 5.0 {
		t.Fatal(counts)
	}
	// using the bot again lifts the mark
	r.s.seen(context.Background(), pbotv1.Wallet, pbotv1.Seen{Caller: caller(pbotv1.Wallet), User: 2})
	counts = r.wallet(t, "GET", "/b/wallet/api/overview", "", http.StatusOK)["counts"].(map[string]any)
	if counts["blocked"] != 1.0 {
		t.Fatal(counts)
	}
	var lines string
	if err := r.s.tenants[pbotv1.Wallet].store.Pool().QueryRow(context.Background(),
		`select string_agg(action || ' ' || actor, ',' order by id) from audit where action like 'broadcast.%'`).Scan(&lines); err != nil {
		t.Fatal(err)
	}
	if strings.Count(lines, "broadcast.create 111") != 2 || !strings.Contains(lines, "broadcast.audience 111") {
		t.Fatal(lines)
	}
}

func TestARestartGoesOnWithoutSendingTwice(t *testing.T) {
	r, calls := served(t)
	r.people(t, 5)
	r.tested(t, calls)
	id := int64(r.wallet(t, "POST", posts, body("history", "k"), http.StatusCreated)["id"].(float64))

	// The bot stops while the second person is being sent to.
	ctx, stop := context.WithCancel(context.Background())
	first := &chats{got: map[int64]int{}, after: func(n int) {
		if n == 2 {
			stop()
		}
	}}
	drive(t, ctx, calls, first)
	if p := r.post(t, id); p.Status != broadcast.PostRunning || p.Sent != 2 {
		t.Fatalf("%+v", p)
	}
	// The next life loses its report for one person, as a crash would.
	lossy := calls
	lossy.Settle = func(ctx context.Context, s pbotv1.BroadcastSettle) (pbotv1.BroadcastSettleReply, error) {
		if s.Op == pbotv1.OpSettle && s.User == 3 {
			return pbotv1.BroadcastSettleReply{}, errors.New("gone")
		}
		return calls.Settle(ctx, s)
	}
	second := &chats{got: map[int64]int{}}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	o := pbotcast.Options(pbotcast.NewQueue(lossy, quiet), broadcast.Telegram{Client: second, Options: second, Log: quiet}, func() bool { return true }, quiet)
	o.Pace = time.Nanosecond
	runner, err := broadcast.NewRunner(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Drive(context.Background()); err == nil {
		t.Fatal("a lost report must end the run")
	}
	third := &chats{got: map[int64]int{}}
	drive(t, context.Background(), calls, third)

	all := map[int64]int{}
	for _, api := range []*chats{first, second, third} {
		for user, n := range api.counts() {
			all[user] += n
		}
	}
	for _, user := range append(seq(5), owner, 900) {
		if all[user] != 1 {
			t.Fatal("sent", all)
		}
	}
	p := r.post(t, id)
	if p.Status != broadcast.PostDone || p.Total != 7 || p.Sent != 6 || p.Unknown != 1 {
		t.Fatalf("%+v", p)
	}
}

func TestSwitchPauseAndStopHoldTheSending(t *testing.T) {
	r, calls := served(t)
	r.people(t, 3)
	r.tested(t, calls)
	id := int64(r.wallet(t, "POST", posts, body("all", "k"), http.StatusCreated)["id"].(float64))
	one := fmt.Sprintf("%s/%d", posts, id)
	nothing := func(why string) {
		t.Helper()
		api := &chats{got: map[int64]int{}}
		drive(t, context.Background(), calls, api)
		if len(api.counts()) != 0 {
			t.Fatal(why, api.counts())
		}
	}
	flip := func(value string) {
		r.wallet(t, "PUT", "/b/wallet/api/features/broadcast", `{"value":"`+value+`"}`, http.StatusOK)
	}
	flip("0")
	nothing("sent while switched off")
	r.wallet(t, "POST", posts, body("test", ""), http.StatusForbidden)
	flip("1")
	r.wallet(t, "POST", one+"/pause", "", http.StatusOK)
	nothing("sent while paused")
	r.wallet(t, "POST", one+"/resume", "", http.StatusOK)
	// stopped after the first person, by the operator
	api := &chats{got: map[int64]int{}}
	api.after = func(int) { r.wallet(t, "POST", one+"/cancel", "", http.StatusOK) }
	drive(t, context.Background(), calls, api)
	p := r.post(t, id)
	if len(api.counts()) != 1 || p.Status != broadcast.PostCancelled || p.Sent != 1 || p.Total != 4 {
		t.Fatal(api.counts(), p)
	}
	nothing("sent after stop")
	// no route deletes a record, and the app's role cannot
	r.wallet(t, "POST", one+"/delete-messages", "", http.StatusMethodNotAllowed)
	if _, err := r.s.tenants[pbotv1.Wallet].store.Pool().Exec(context.Background(), `delete from broadcasts`); err == nil {
		t.Fatal("the service may delete broadcasts")
	}
}

func TestOnlyTheBotItselfTakesItsBroadcasts(t *testing.T) {
	r := setup(t)
	for _, c := range []pbotv1.Caller{caller(pbotv1.Ads), {ServiceID: pbotv1.Service(pbotv1.Wallet), ServiceKey: "no"}} {
		if _, ok := r.s.claim(context.Background(), pbotv1.Wallet, pbotv1.BroadcastClaim{Caller: c, Op: pbotv1.OpRunning}); ok {
			t.Fatal("claimed", c.ServiceID)
		}
		if _, ok := r.s.settle(context.Background(), pbotv1.Wallet, pbotv1.BroadcastSettle{Caller: c, Op: pbotv1.OpFinish, ID: 1}); ok {
			t.Fatal("settled", c.ServiceID)
		}
	}
	if slices.Contains(pbotv1.Keys(pbotv1.Wallet), pbotv1.KeyBroadcast) != true || !pbotv1.Default(pbotv1.KeyBroadcast) {
		t.Fatal("the broadcast switch is missing")
	}
}
