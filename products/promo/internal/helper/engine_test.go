package helper_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/helper/helpertest"
)

const instance, goodKey = helpertest.Instance, helpertest.Key

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type keyStore struct{ sealed []byte }

func (k *keyStore) HelperKey(context.Context) ([]byte, error) { return k.sealed, nil }
func (k *keyStore) SaveHelperKey(_ context.Context, b []byte) error {
	k.sealed = b
	return nil
}

type files map[string][]byte

func (f files) DownloadFile(_ context.Context, id string, _ int64) ([]byte, error) { return f[id], nil }

func client(t *testing.T, conn *natsx.Conn) (*helper.Client, *keyStore) {
	t.Helper()
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	st := &keyStore{}
	return helper.NewClient(conn, instance, st, box, quiet()), st
}

func on(context.Context) bool { return true }

func request() helper.Request {
	return helper.Request{ID: "job:1", Chat: -100, Content: banner.Content{Text: "hi"}}
}

func TestWithoutABusOrAKeyThereIsNoHelperAtAll(t *testing.T) {
	c := helper.NewClient(nil, instance, &keyStore{}, &secretbox.Box{}, quiet())
	if c != nil || helper.NewEngine(c, files{}, on, quiet()) != nil {
		t.Fatal("the feature must not exist")
	}
}

func TestBesideAnOldMemberBotHelpersAreSimplyNotAvailable(t *testing.T) {
	c, st := client(t, helpertest.Broker(t)) // nothing serves the poster subjects
	if c.Ensure(context.Background(), "signed") || st.sealed != nil {
		t.Fatal("nobody answered; nothing may be on")
	}
	e := helper.NewEngine(c, files{}, on, quiet())
	_, handled, err := e.Post(context.Background(), request())
	if handled || err != nil {
		t.Fatal("the own bot sends:", handled, err)
	}
}

func TestEnrolmentKeepsTheKeySealedAndHappensOnce(t *testing.T) {
	conn := helpertest.Broker(t)
	s := helpertest.Serve(t, conn)
	c, st := client(t, conn)
	ctx := context.Background()
	if c.Ensure(ctx, "") || c.Ensure(ctx, "forged") {
		t.Fatal("no identity, or a wrong one, enrols nobody")
	}
	for range 2 {
		if !c.Ensure(ctx, "signed") {
			t.Fatal("a signed identity enrols")
		}
	}
	if s.Enrolled != 1 {
		t.Fatal("enrolled", s.Enrolled)
	}
	if len(st.sealed) == 0 || strings.Contains(string(st.sealed), goodKey) {
		t.Fatal("the key must be stored sealed")
	}
}

func TestABannersFileIsUploadedInChunksAndThePostRemembered(t *testing.T) {
	conn := helpertest.Broker(t)
	s := helpertest.Serve(t, conn)
	c, _ := client(t, conn)
	ctx := context.Background()
	c.Ensure(ctx, "signed")
	data := []byte(strings.Repeat("x", posterv1.ChunkSize*2+7))
	e := helper.NewEngine(c, files{"f1": data}, on, quiet())
	r := request()
	r.Content = banner.Content{Text: "cap", Caption: true, Media: &banner.Media{Kind: "photo", FileID: "f1"}}
	r.Buttons = &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: "go", URL: "https://t.me/x", IconCustomEmojiID: "77"}}}}
	id, handled, err := e.Post(ctx, r)
	if err != nil || !handled || id != 501 {
		t.Fatal(id, handled, err)
	}
	if len(s.Uploaded) != len(data) || s.Posts[0].Content.Media == nil || s.Posts[0].Content.Buttons[0][0].IconEmojiID != "77" {
		t.Fatal("file or buttons lost:", len(s.Uploaded))
	}
	if !e.Made(-100, 501) || e.Made(-100, 502) {
		t.Fatal("only what a helper posted counts as made")
	}
}

func TestEveryRefusalBecomesWhatTheQueueUnderstands(t *testing.T) {
	refusal := func(reason string) *errorsv1.Error {
		return errorsv1.New(errorsv1.CodeFailedPrecondition, "no").WithReason(reason)
	}
	cases := []struct {
		reason  string
		handled bool
		code    int // of the tg.APIError; 0 for any other error
	}{
		{posterv1.ReasonRateLimited, true, 429},
		{posterv1.ReasonUncertain, true, 400},
		{posterv1.ReasonBusy, true, 0},
		{posterv1.ReasonNoHelper, false, 0},
		{posterv1.ReasonNotAdmin, false, 0},
		{posterv1.ReasonOff, false, 0},
	}
	conn := helpertest.Broker(t)
	s := helpertest.Serve(t, conn)
	c, _ := client(t, conn)
	ctx := context.Background()
	c.Ensure(ctx, "signed")
	e := helper.NewEngine(c, files{}, on, quiet())
	for _, tc := range cases {
		s.Refuse = refusal(tc.reason)
		if tc.reason == posterv1.ReasonRateLimited {
			s.Refuse = refusal(tc.reason).WithDetail(posterv1.DetailRetryAfter, "17")
		}
		_, handled, err := e.Post(ctx, request())
		if handled != tc.handled || (err != nil) != tc.handled {
			t.Fatal(tc.reason, handled, err)
		}
		var api *tg.APIError
		if errors.As(err, &api) != (tc.code != 0) || tc.code != 0 && api.Code != tc.code {
			t.Fatal(tc.reason, err)
		}
		if tc.code == 429 && api.RetryAfter != 17*time.Second {
			t.Fatal(api.RetryAfter)
		}
	}
}

func TestTheOwnersSwitchStopsEverythingBeforeItLeaves(t *testing.T) {
	conn := helpertest.Broker(t)
	s := helpertest.Serve(t, conn)
	c, _ := client(t, conn)
	c.Ensure(context.Background(), "signed")
	e := helper.NewEngine(c, files{}, func(context.Context) bool { return false }, quiet())
	_, handled, err := e.Post(context.Background(), request())
	if handled || err != nil || len(s.Posts) != 0 {
		t.Fatal(handled, err, s.Posts)
	}
}
