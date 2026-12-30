package linkapi_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/member/internal/check"
	"github.com/mrjvadi/products/member/internal/invite"
	"github.com/mrjvadi/products/member/internal/linkapi"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

type fakeAnswers struct {
	res linkv1.CheckResult
	err error
	got struct{ caller string }
}

func (f *fakeAnswers) Check(_ context.Context, caller string, _, _ int64) (linkv1.CheckResult, error) {
	f.got.caller = caller
	return f.res, f.err
}
func (f *fakeAnswers) Channels(context.Context) (linkv1.ChannelsResult, error) {
	return linkv1.ChannelsResult{Channels: []linkv1.Channel{{ChatID: -100, Title: "T", OK: true, AcceptsRequests: true}}}, nil
}

type world struct {
	client   *link.Client
	provider link.Self
	answers  *fakeAnswers
	inviter  *fakeInviter
	switches fakeSwitches
	other    *link.Client // a bot that was never paired
}

// fakeSwitches is the set of features that are off.
type fakeSwitches map[string]bool

func (f fakeSwitches) On(_ context.Context, key string) bool { return !f[key] }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func setup(t *testing.T) *world {
	t.Helper()
	db := testdb.New(t)
	url := memberlinktest.NATS(t)
	box, err := secretbox.New("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	open := func(inst string) *link.PGStore {
		st, err := store.Open(context.Background(), db.AppDSN, inst)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(st.Close)
		return link.NewPGStore(st.Pool(), box)
	}
	conn := func() *nats.Conn {
		c, err := nats.Connect(url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	prov, cons, stranger := open("prov"), open("cons"), open("stranger")
	provSelf := link.Self{Address: link.AddressOf("prov"), Product: "member", Username: func() string { return "member_bot" }}
	consSelf := link.Self{Address: link.AddressOf("cons"), Product: "uploader", Username: func() string { return "up_bot" }}
	otherSelf := link.Self{Address: link.AddressOf("stranger"), Product: "uploader", Username: func() string { return "evil_bot" }}

	ctx := t.Context()
	_, in, err := prov.Create(ctx, link.NewPair{Address: consSelf.Address, Product: "uploader", Username: "up_bot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cons.Put(ctx, link.NewPair{Address: provSelf.Address, Product: "member", Username: "member_bot"}, in); err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Confirm(ctx, consSelf.Address); err != nil {
		t.Fatal(err)
	}
	// the stranger holds a key with the right id but the wrong bytes
	if _, err := stranger.Put(ctx, link.NewPair{Address: provSelf.Address, Product: "member"}, in2(in)); err != nil {
		t.Fatal(err)
	}

	w := &world{provider: provSelf, answers: &fakeAnswers{}, inviter: &fakeInviter{}, switches: fakeSwitches{}}
	srv := link.NewServer(conn(), provSelf, prov, quiet(), link.WithCallTimeout(300*time.Millisecond))
	linkapi.Register(srv, w.answers, w.inviter, w.switches)
	var wg sync.WaitGroup
	sctx, cancel := context.WithCancel(ctx)
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Start(sctx) }()
	t.Cleanup(func() { cancel(); wg.Wait() })
	time.Sleep(200 * time.Millisecond) // the subscription is made in Start

	w.client = link.NewClient(conn(), consSelf, cons, quiet(), link.WithCallTimeout(500*time.Millisecond))
	w.other = link.NewClient(conn(), otherSelf, stranger, quiet(), link.WithCallTimeout(500*time.Millisecond))
	return w
}

// in2 is a key with the right id but the wrong bytes.
func in2(in link.Issued) link.Issued {
	k := in.Key
	k[0] ^= 0xff
	return link.Issued{KeyID: in.KeyID, Key: k}
}

func TestAPairedBotGetsTheAnswerAndTheServerKnowsWhoAsked(t *testing.T) {
	w := setup(t)
	w.answers.res = linkv1.CheckResult{State: linkv1.StateRequested, Pass: true, CheckedAt: 5}
	var res linkv1.CheckResult
	if err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: -100, UserID: 7}, &res); err != nil {
		t.Fatal(err)
	}
	if res.State != linkv1.StateRequested || !res.Pass || w.answers.got.caller != link.AddressOf("cons") {
		t.Fatal(res, w.answers.got)
	}
	var chans linkv1.ChannelsResult
	if err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberChannels, nil, &chans); err != nil || len(chans.Channels) != 1 {
		t.Fatal(chans, err)
	}
}

// M7
func TestABotWithoutAValidKeyGetsNoAnswerAtAll(t *testing.T) {
	w := setup(t)
	err := w.other.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: -100, UserID: 7}, nil)
	if !errors.Is(err, link.ErrNoAnswer) {
		t.Fatal("a bot with a wrong key must hear nothing, got:", err)
	}
	var refused link.ErrRefused
	if errors.As(err, &refused) {
		t.Fatal("the refusal revealed something:", refused.Code)
	}
}

func TestABadQuestionIsRefusedWithACodeAndAnErrorIsNeverALeak(t *testing.T) {
	w := setup(t)
	var refused link.ErrRefused
	err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: 5, UserID: 7}, nil)
	if !errors.As(err, &refused) || refused.Code != "bad_request" {
		t.Fatal(err)
	}
	w.answers.err = check.ErrLimited
	err = w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: -100, UserID: 7}, nil)
	if !errors.As(err, &refused) || refused.Code != "rate_limited" {
		t.Fatal(err)
	}
	w.answers.err = errors.New("password=hunter2 database exploded")
	err = w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: -100, UserID: 7}, nil)
	if !errors.As(err, &refused) || refused.Code != "internal" {
		t.Fatal(err)
	}
}

func TestAnAnswerThatContradictsItselfIsNeverSent(t *testing.T) {
	w := setup(t)
	w.answers.err = nil
	w.answers.res = linkv1.CheckResult{State: linkv1.StateUnknown, Pass: true}
	var res linkv1.CheckResult
	err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberCheck, linkv1.CheckBody{ChatID: -100, UserID: 7}, &res)
	var refused link.ErrRefused
	if !errors.As(err, &refused) || res.Pass {
		t.Fatal("an unknown that passes reached the client", res, err)
	}
}

type fakeInviter struct {
	err  error
	rows []invite.Row
}

func (f *fakeInviter) Link(_ context.Context, chat int64, name string) (string, error) {
	return "https://t.me/+" + name, f.err
}

func (f *fakeInviter) Stats(context.Context, []string, string) ([]invite.Row, error) {
	return f.rows, f.err
}

func TestAnInviteLinkAndItsCountersTravelOverTheBus(t *testing.T) {
	w := setup(t)
	var res linkv1.InviteResult
	if err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberInvite, linkv1.InviteBody{ChatID: -100, Name: "p1b2"}, &res); err != nil || res.URL != "https://t.me/+p1b2" {
		t.Fatal(res, err)
	}
	w.inviter.rows = []invite.Row{{Name: "p1b2", Day: "2026-12-10", Joined: 3}}
	var st linkv1.StatsResult
	if err := w.client.Call(context.Background(), w.provider.Address, linkv1.OpMemberStats, linkv1.StatsBody{Names: []string{"p1b2"}, FromDay: "2026-12-01"}, &st); err != nil ||
		len(st.Rows) != 1 || st.Rows[0].Joined != 3 {
		t.Fatal(st, err)
	}
}

func TestInviteRefusalsCarryTheirCodeAndABadBodyIsRefused(t *testing.T) {
	w := setup(t)
	call := func(body any, op string) string {
		var refused link.ErrRefused
		if err := w.client.Call(context.Background(), w.provider.Address, op, body, nil); !errors.As(err, &refused) {
			t.Fatal("expected a refusal, got", err)
		}
		return refused.Code
	}
	good := linkv1.InviteBody{ChatID: -100, Name: "a"}
	for err, code := range map[error]string{invite.ErrUnknownChannel: "unknown_channel", invite.ErrNoInviteRight: "no_invite_right", invite.ErrTelegram: "telegram", errors.New("db"): "internal"} {
		w.inviter.err = err
		if got := call(good, linkv1.OpMemberInvite); got != code {
			t.Errorf("%v: code %s, want %s", err, got, code)
		}
	}
	w.inviter.err = nil
	if got := call(linkv1.InviteBody{ChatID: 5, Name: "a"}, linkv1.OpMemberInvite); got != "bad_request" {
		t.Error(got)
	}
	if got := call(linkv1.StatsBody{FromDay: "2026-12-01"}, linkv1.OpMemberStats); got != "bad_request" {
		t.Error(got)
	}
}

func TestSwitchedOffOpsSayFeatureOffAndNeverPassAnyone(t *testing.T) {
	w := setup(t)
	w.answers.res = linkv1.CheckResult{State: linkv1.StateMember, Pass: true, CheckedAt: 5}
	for _, key := range []string{settings.FeatureAnswerChecks, settings.FeaturePeerStats, settings.FeatureBot} {
		w.switches[key] = true
	}
	for op, body := range map[string]any{
		linkv1.OpMemberCheck: linkv1.CheckBody{ChatID: -100, UserID: 7}, linkv1.OpMemberChannels: nil,
		linkv1.OpMemberStats:  linkv1.StatsBody{Names: []string{"p1b2"}, FromDay: "2026-12-01"},
		linkv1.OpMemberInvite: linkv1.InviteBody{ChatID: -100, Name: "p1b2"},
	} {
		var res linkv1.CheckResult
		err := w.client.Call(context.Background(), w.provider.Address, op, body, &res)
		var refused link.ErrRefused
		if !errors.As(err, &refused) || refused.Code != "feature_off" || res.Pass {
			t.Error(op, err, res)
		}
	}
}
