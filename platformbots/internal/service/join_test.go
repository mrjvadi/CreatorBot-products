package service

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/botkit/pbot"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

const (
	locks = "/b/wallet/api/locks"
	page  = "platform-wallet"
)

func (r *rig) wallet(t *testing.T, method, path, body string, want int) map[string]any {
	t.Helper()
	code, out := r.call(t, owner, page, method, path, body)
	if code != want {
		t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func (r *rig) ask(t *testing.T, user int64) pbotv1.GateReply {
	t.Helper()
	got, ok := r.s.gate(context.Background(), pbotv1.Wallet, pbotv1.GateRequest{Caller: caller(pbotv1.Wallet), User: user})
	if !ok {
		t.Fatal("refused")
	}
	return got
}

func addLock(t *testing.T, r *rig) {
	t.Helper()
	r.wallet(t, "PUT", "/b/wallet/api/features/force_join", `{"value":"1"}`, http.StatusOK)
	r.wallet(t, "POST", locks, `{"ref":"-1001","title":"Our channel","source":"own","url":"https://t.me/+abcdef"}`, http.StatusCreated)
}

func TestTheGateStopsOnlySomeoneKnownToBeOutside(t *testing.T) {
	r := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	wait := r.s.Start(ctx)
	defer func() { cancel(); wait() }()
	if !r.ask(t, 5).Open {
		t.Fatal("closed before anything was set up")
	}
	// a channel no pool bot administers, or one without a button, is refused
	r.wallet(t, "POST", locks, `{"ref":"-2002","title":"x","source":"own","url":"https://t.me/+xxxxxx"}`, http.StatusBadRequest)
	r.wallet(t, "POST", locks, `{"ref":"-1001","source":"own","url":"https://t.me/+xxxxxx"}`, http.StatusBadRequest)
	addLock(t, r)
	cfg, _ := r.s.config(ctx, pbotv1.Wallet, caller(pbotv1.Wallet))
	if !cfg.Join {
		t.Fatal("the bot is not told to ask")
	}
	got := r.ask(t, 5)
	if got.Open || len(got.Items) != 1 || got.Items[0] != (pbotv1.GateItem{Title: "Our channel", URL: "https://t.me/+abcdef"}) {
		t.Fatalf("%+v", got)
	}
	r.pool.set(func() { r.pool.in[5] = true })
	if !r.ask(t, 5).Open {
		t.Fatal("a member is stopped")
	}
	r.pool.set(func() { r.pool.down = true })
	if !r.ask(t, 6).Open {
		t.Fatal("an unreadable list shut someone out")
	}
	r.pool.set(func() { r.pool.down = false })
	// another bot's caller and another bot's channels
	if _, ok := r.s.gate(ctx, pbotv1.Wallet, pbotv1.GateRequest{Caller: caller(pbotv1.Ads), User: 6}); ok {
		t.Fatal("adsbot asked the wallet's gate")
	}
	if _, o := r.call(t, owner, "platform-ads", "GET", "/b/ads/api/locks", ""); len(o["items"].([]any)) != 0 {
		t.Fatal(o)
	}
	// the join record is kept, and survives removing the channel
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		o := r.wallet(t, "GET", "/b/wallet/api/join", "", 200)
		c := o["counts"].([]any)
		if len(c) == 1 && c[0].(map[string]any)["viewers"] == 1.0 && c[0].(map[string]any)["members"] == 1.0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(o)
		}
	}
	list := r.wallet(t, "GET", locks, "", 200)
	id := int64(list["items"].([]any)[0].(map[string]any)["id"].(float64))
	r.wallet(t, "DELETE", fmt.Sprintf("%s/%d", locks, id), "", 200)
	runs, total, err := r.s.tenants[pbotv1.Wallet].join.reports.Runs.List(ctx, "", 10, 0)
	if err != nil || total != 1 || runs[0].EndedAt == nil || runs[0].Members != 1 {
		t.Fatal(runs, total, err)
	}
}

func TestSwitchedOffTheGateIsOpen(t *testing.T) {
	r := setup(t)
	addLock(t, r)
	r.wallet(t, "PUT", "/b/wallet/api/features/force_join", `{"value":"0"}`, http.StatusOK)
	cfg, _ := r.s.config(context.Background(), pbotv1.Wallet, caller(pbotv1.Wallet))
	if !r.ask(t, 5).Open || cfg.Join {
		t.Fatal("off, and still asked")
	}
}

// The bot's client against the service over a real broker: the replies must be
// the envelope natsx.Request reads.
func TestABotHearsTheServiceOverNATS(t *testing.T) {
	r := setup(t)
	addLock(t, r)
	r.wallet(t, "PUT", "/b/wallet/api/features/transfer", `{"value":"0"}`, http.StatusOK)
	srv, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatal(err)
	}
	go srv.Start()
	defer srv.Shutdown()
	if !srv.ReadyForConnections(5 * time.Second) {
		t.Fatal("no broker")
	}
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bot := pbot.Connect(ctx, connect("walletbot"), pbotv1.Wallet, "secret", nil, quiet)
	if bot.On(pbotv1.KeyTransfer) || !bot.On(pbotv1.KeyForceJoin) {
		t.Fatal("the bot did not hear the switches")
	}
	got, err := natsx.Request[pbotv1.GateRequest, pbotv1.GateReply](ctx, connect("walletbot-2"), pbotv1.SubjGate(pbotv1.Wallet),
		pbotv1.GateRequest{Caller: caller(pbotv1.Wallet), User: 9})
	if err != nil || got.Open || len(got.Items) != 1 {
		t.Fatal(got, err)
	}
}
